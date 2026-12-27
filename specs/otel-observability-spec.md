---
title: gh-aw OpenTelemetry Observability Specification
description: Formal W3C-style specification for observability contract for GitHub Agentic Workflows using OpenTelemetry traces, metrics, logs, and OTLP export.
version: 0.15.0
status: Working Draft
date: 2026-12-23
last_updated: 2026-12-23
editors:
  - GitHub gh-aw Team
---

# gh-aw OpenTelemetry Observability Specification

**Version**: 0.15.0
**Status**: Working Draft  
**Publication Date**: December 23, 2026
**Latest Version**: https://github.com/github/gh-aw/blob/main/specs/otel-observability-spec.md  
**Previous Version**: 0.14.0
**Editors**: GitHub gh-aw Team

---

## Abstract

This specification defines the compatibility-first OpenTelemetry observability contract for GitHub Agentic Workflows (`gh-aw`). It specifies the existing `observability.otlp` configuration surface, OTLP export behavior, trace-context compatibility variables, resource identity, built-in span attributes, local telemetry mirrors, security controls, and conformance obligations. The v0.4.0 compatibility baseline preserves the contract already used by workflows, dashboards, and artifacts, and treats additional OpenTelemetry alignment as additive evolution rather than a replacement standard.

## Status of This Document

This document is a **Working Draft** maintained by the GitHub `gh-aw` Team. It may be changed, replaced, or made obsolete by subsequent versions.

Version 0.15.0 adds two optional model-list provenance attributes to the
agent job conclusion span. The attributes are derived only from protected AWF
proxy logs, are emitted only within the existing model-routing conclusion-span
block, and fail closed when evidence or validation is absent. All existing
telemetry, compatibility, security, and non-fatal-export obligations remain
unchanged.

Sections explicitly marked **Informative** are non-normative. All other sections are normative unless stated otherwise.

Implementation mapping, validation requirements, and compatibility test expectations are defined in this version 0.15.0 specification as one authoritative contract.

Implementations claiming conformance MUST identify the version and conformance classes they implement. A conformance claim for version 0.15.0 is a compatibility claim: it MUST preserve externally observable behavior documented by this specification unless a later specification explicitly defines a migration period and compatibility alias.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Observability Architecture](#4-observability-architecture)
5. [Configuration Model](#5-configuration-model)
6. [Runtime Environment and Export](#6-runtime-environment-and-export)
7. [Context Propagation](#7-context-propagation)
8. [Resource and Instrumentation Identity](#8-resource-and-instrumentation-identity)
9. [Trace Model](#9-trace-model)
10. [Span and Event Contracts](#10-span-and-event-contracts)
11. [Metrics Contract](#11-metrics-contract)
12. [Logs Contract](#12-logs-contract)
13. [Adoption Evaluation](#13-adoption-evaluation)
14. [Local Mirrors and Artifacts](#14-local-mirrors-and-artifacts)
15. [Security and Privacy](#15-security-and-privacy)
16. [Reliability and Failure Handling](#16-reliability-and-failure-handling)
17. [Compliance Testing](#17-compliance-testing)
18. [References](#18-references)
19. [Change Log](#19-change-log)

---

## 1. Introduction

### 1.1 Purpose

This specification ensures that `gh-aw` observability is interoperable, testable, safe by default, and aligned with OpenTelemetry conventions.

A conforming implementation enables operators to answer the following questions:

- **Metrics**: Is workflow or AI behavior unhealthy, slow, expensive, or unreliable at aggregate scale?
- **Traces**: Which job, model request, tool execution, gateway operation, or external dependency caused a specific run to fail or become slow?
- **Logs and events**: What exact diagnostic, policy, exception, or exporter condition occurred?

### 1.2 Scope

This specification covers:

- `observability.otlp` workflow configuration;
- endpoint and header normalization;
- direct-export and Collector-mediated export modes;
- W3C Trace Context propagation across jobs, child workflows, containers, HTTP, JSON-RPC, and MCP;
- CI/CD, GenAI, MCP, HTTP, RPC, and repository-specific telemetry attributes;
- trace, metric, log, and local-mirror contracts;
- outcome evaluation and long-lived correlation;
- security, privacy, cardinality, and reliability requirements.

This specification does not define vendor-specific dashboards, retention policies, model-quality algorithms, backend pricing formulas, or a requirement to use a particular OpenTelemetry backend.

### 1.3 Design Goals

The design goals are:

1. **Standards first**: Reuse applicable OpenTelemetry conventions before defining custom attributes.
2. **Compatibility first**: Preserve the telemetry fields, files, and environment variables already documented for users.
3. **Additive standards alignment**: Add standard OpenTelemetry aliases when useful, without replacing shipped `gh-aw` fields or GenAI attributes.
4. **Correct temporal containment**: New parent-child relationships SHOULD contain the operations represented by their child spans.
5. **Safe defaults**: Do not capture prompts, responses, credentials, or unbounded payloads by default.
6. **Graceful degradation**: Observability failure SHOULD NOT fail useful workflow execution.
7. **Portable correlation**: Support W3C `traceparent` while preserving `GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID` as stable compatibility variables.
8. **Bounded cardinality**: Unique run, commit, item, or user identifiers MUST NOT be metric dimensions by default.

---

## 2. Conformance

### 2.1 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

### 2.2 Conformance Classes

This specification defines the following conformance classes:

| Class | Responsibility |
|---|---|
| **Compiler** | Parses workflow observability configuration, validates it, and emits the runtime contract. |
| **Runtime Instrumentation** | Creates resources, built-in spans, optional metrics/logs/events/links, and local mirrors. |
| **Exporter** | Sends telemetry through direct OTLP export or an OpenTelemetry Collector and implements retry and fan-out behavior. |
| **Gateway Instrumentation** | Propagates context and instruments MCP, JSON-RPC, HTTP, proxy, and backend operations. |
| **Artifact Producer** | Persists local telemetry mirrors and associated manifests as workflow artifacts. |
| **Validator** | Verifies emitted telemetry and implementation behavior against this specification. |

An implementation MAY conform to one or more classes. It MUST state each claimed class.

### 2.3 Compliance Levels

| Level | Name | Requirements |
|---|---|---|
| **Level 1** | Stable Configuration and Export | Compiler configuration, validation, endpoint/header normalization, compatibility runtime variables, direct OTLP export, and secret-safe setup in Sections 5 and 6. |
| **Level 2** | Compatible Correlation | Level 1 plus resource identity, stable trace IDs, W3C `TRACEPARENT` compatibility, built-in setup/conclusion/agent spans, MCP gateway correlation, local mirrors, and artifact safety. |
| **Level 3** | Extended Observability | Level 2 plus optional OpenTelemetry-native root/job spans, metrics, structured logs, outcome links, Collector mode, and other additive records. |

A claim of a compliance level MUST satisfy every MUST and MUST NOT requirement applicable to the implementation's conformance classes at that level. Level 3 features MUST be additive: they MUST NOT remove or rename Level 1 or Level 2 fields, files, environment variables, or span attributes. The only exception is the version 0.12.0 GenAI default (§6.7), which changes the default built-in agent span shape and stops emitting compatibility-only names by default; compatibility mode (`gen_ai_compat`) keeps every one of them.

An implementation that does not satisfy every applicable requirement MAY describe itself as **partially implemented**, but MUST NOT claim conformance at that level.

### 2.4 Extension Conformance

Repository-specific attributes and instruments MAY be added. An extension:

- MUST NOT change the meaning of a standard OpenTelemetry attribute;
- MUST NOT reuse a standard name with an incompatible type;
- MUST use a documented namespace;
- MUST document stability and cardinality expectations;
- MUST NOT claim to be an OpenTelemetry standard unless accepted by the relevant OpenTelemetry specification process.

---

## 3. Terminology

| Term | Definition |
|---|---|
| **Workflow run** | One execution of a GitHub Actions workflow. |
| **Pipeline root span** | The real root span representing the complete workflow run. |
| **Job span** | A child span representing one GitHub Actions job for its complete measured lifetime. |
| **Agent invocation** | Execution of an AI agent or agent framework, potentially containing several model and tool operations. |
| **Model operation** | One logical request to a generative model, including automatic retries observed by the caller. |
| **Tool operation** | Execution of one tool, function, command, API operation, or MCP method. |
| **OTLP entry** | A normalized endpoint record containing a URL and optional exporter-only headers. |
| **Primary endpoint** | The first endpoint after normalization, used for single-endpoint compatibility. |
| **Collector mode** | Export through a local or remote OpenTelemetry Collector. |
| **Direct mode** | Export directly from `gh-aw` instrumentation to a vendor OTLP endpoint. |
| **Telemetry mirror** | A local JSON Lines representation of telemetry records produced independently of remote export success. |
| **Span link** | A non-parental relationship from one span to another span context, used for delayed or asynchronous correlation. |
| **Sensitive content** | Prompts, model output, tool arguments, tool results, source snippets, credentials, personal data, private repository data, or equivalent content. |
| **High-cardinality value** | A value with a large or unbounded number of distinct values, including run IDs, commit SHAs, item URLs, user IDs, and arbitrary text. |

---

## 4. Observability Architecture

### 4.1 Signal Responsibilities

A conforming Level 3 implementation MUST support the following signal model:

| Signal | Purpose |
|---|---|
| **Traces** | Explain the structure and latency of one workflow run. |
| **Metrics** | Monitor aggregate behavior across runs. |
| **Logs** | Preserve detailed diagnostics and audit-relevant events. |

A metric MUST NOT be represented only as a fleet-summary span when the value is intended for aggregation across multiple runs.

### 4.2 Component Model

Collector mode is RECOMMENDED for production because it separates exporter credentials from agent execution and provides centralized batching, retry, filtering, and fan-out.

Direct mode is part of the stable compatibility contract and MUST remain available for existing workflows.

### 4.3 Trust Boundaries

The compiler, telemetry helper, and Collector are trusted observability components.

Agent commands, generated code, tool processes, checked-out repository content, and externally supplied issue or pull-request content MUST be treated as potentially untrusted.

Exporter credentials MUST be made available only to trusted observability components. They MUST NOT be exposed to an untrusted agent process unless no supported isolation mechanism exists and the deployment explicitly accepts that risk.

### 4.4 Time Model

All timestamps MUST use Unix epoch nanoseconds in OTLP records.

Custom duration metrics defined by this specification MUST use seconds (`s`).

Clock comparisons across jobs SHOULD tolerate runner clock skew. Implementations SHOULD derive job duration from timestamps captured on the same runner whenever possible.

---

## 5. Configuration Model

### 5.1 Frontmatter Declaration

A workflow MAY declare `observability.otlp` as either the literal value `false` or an object.

The `false` form is an explicit opt-out. When the main workflow's `observability.otlp` value is `false`, the compiler:

- MUST treat remote OTLP export as disabled for that workflow;
- MUST NOT merge `observability.otlp` configuration from imported workflows;
- MUST NOT inject compiler-managed OTLP environment variables or credential references;
- MUST preserve environment variables and credential references explicitly authored by the workflow; and
- MUST NOT disable local telemetry mirrors or artifacts that are otherwise produced by the runtime.

When `observability.otlp` is absent:

- the compiler MUST NOT configure remote OTLP export;
- the runtime MAY still produce local telemetry mirrors;
- the runtime MAY still propagate trace context for local correlation.

The stable object contains `endpoint`, `metrics-endpoint`, `headers`, `if-missing`, `attributes`, `resource-attributes`, `github-app`, and `workload-identity`. Object and array endpoints MAY specify `metrics-url`. When an endpoint specifies `metrics-url`, the compiler MUST preserve the field's presence and string value, including an explicitly empty string, through endpoint normalization and serialization. When `metrics-url` is omitted, the compiler MUST omit the corresponding serialized `metrics_url` field. These rules MUST apply equally to endpoints declared by the main workflow and imported workflows. Future fields such as `mode`, `signals`, or `capture-content` MAY be added only after they are implemented, documented, and accepted by the frontmatter schema. Until then, a strict schema MAY reject those future fields.

### 5.2 Endpoint Forms

The `endpoint` field MUST accept exactly these forms:

1. a URL string;
2. an object containing `url` and optional `headers`;
3. an ordered array of objects containing `url` and optional `headers`.

The compiler MUST normalize accepted forms into an ordered list of OTLP entries.

The compiler MUST preserve whether `metrics-url` was omitted or explicitly
specified for each normalized entry. An explicitly specified empty
`metrics-url` MUST remain an empty serialized `metrics_url` value; an omitted
`metrics-url` MUST remain absent from the serialized entry.

An entry without a non-empty URL MUST be discarded with a diagnostic.

If no valid entry remains, remote export MUST be treated as disabled and `if-missing` behavior MUST apply.

### 5.3 Headers

Header declarations MAY be a map from header name to string value or a comma-separated `key=value` string compatible with the selected exporter.

Map-form headers MUST be serialized deterministically by ascending header name.

Top-level `headers` MUST apply only to the string endpoint form. Object and array forms MUST use per-entry headers.

Headers MUST be classified as secrets unless explicitly documented otherwise.

Headers MUST NOT be included in generated gateway JSON, job summaries, logs, span attributes, metric attributes, or telemetry mirrors.

For compatibility with existing multi-endpoint fan-out, trusted exporter variables such as `OTEL_EXPORTER_OTLP_HEADERS`, `GH_AW_OTLP_ALL_HEADERS`, or `GH_AW_OTLP_ENDPOINTS` MAY carry endpoint-local header material. When they do, implementations MUST mask the values before diagnostics and MUST NOT pass them to untrusted agent commands, generated code, or backend tool processes unless explicitly documented by that runtime boundary.

### 5.4 Sentry Compatibility

For a statically identifiable Sentry OTLP endpoint, the compiler MAY rewrite an `Authorization` header to `x-sentry-auth` when required by the supported Sentry ingestion contract.

Such rewriting MUST be documented as vendor-specific compatibility behavior and MUST NOT change headers for non-Sentry endpoints.

### 5.5 Missing-Value Policy

`if-missing` MUST accept `error`, `warn`, and `ignore`. The default MUST be `error`.

Invalid values MUST cause compile-time validation failure when statically known. If an invalid value can only be detected at runtime, it MUST be treated as `error` and a structured diagnostic MUST be emitted.

The policy applies to required exporter setup values, not to ordinary telemetry delivery failure after valid setup.

### 5.6 Reserved Extension Fields

`mode`, `signals`, and `capture-content` are reserved extension fields. They are not part of the Level 1 or Level 2 compatibility contract established by the v0.4.0 baseline.

If an implementation adds `mode`, it SHOULD accept `collector`, `direct`, and `auto`, and direct export MUST remain available for existing workflows.

If an implementation adds `signals`, it SHOULD allow a subset of `traces`, `metrics`, and `logs`, but traces MUST remain the default for compatibility with current workflows.

If an implementation adds `capture-content`, its default MUST be `none`. `metadata` MAY record sizes, counts, MIME types, hashes, and classification labels, but MUST NOT record raw prompts, model responses, tool arguments, or tool results. `full` MUST require explicit opt-in and MUST be rejected unless the implementation has an active redaction policy and the workflow is authorized to export sensitive content.

### 5.7 Static Endpoint Allowlisting

When an endpoint URL is statically resolvable, the compiler MUST extract its hostname and add it to the network allowlist required by the workflow sandbox.

Expressions such as `${{ secrets.OTLP_ENDPOINT }}` MUST NOT produce a compile-time hostname allowlist entry.

### 5.8 Default Fallback

When the main workflow's frontmatter does not declare `observability.otlp: false`, and no `observability.otlp` endpoint is declared in its own frontmatter or in any imported workflow, the compiler MUST fall back to a repository- or organization-level default endpoint expressed as `${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}` with headers `${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}`. The secret takes precedence when both endpoint values are configured; implementations MUST require clearing both endpoint values to disable export when both are present.

An explicit `observability.otlp: false` in the main workflow's frontmatter takes precedence over imported observability declarations and MUST suppress this default fallback. An explicit `observability.otlp` endpoint from frontmatter or an import MUST take precedence over the default fallback; the fallback MUST only apply when no endpoint entry can be resolved from frontmatter or imports.

The compiler MUST set the effective `if-missing` policy to `ignore` for the default fallback path when the workflow has not explicitly configured `if-missing`. This makes an unset `GH_AW_DEFAULT_OTLP_ENDPOINT` a silent no-op instead of a compile- or runtime-time failure.

A default fallback endpoint that resolves to a non-empty URL without its configured headers MUST fail the default-credentials check with a diagnostic identifying the missing headers secret. When the effective `if-missing` policy is `ignore`, every runtime exporter MUST also omit the endpoint before any network call, including exporters in jobs that do not execute that check. The complete fail-closed behavior and ordering are specified in §16.6.

The compiler MUST NOT emit an env-block mapping key that the workflow's own `env:` block already defines. When a user-defined key already exists (for example `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES`, `OTEL_EXPORTER_OTLP_HEADERS`, `GH_AW_OTLP_ALL_HEADERS`, `GH_AW_OTLP_ENDPOINTS`, `GH_AW_OTLP_IF_MISSING`, or `GH_AW_OTLP_ATTRIBUTES`), the compiler MUST skip injecting that key rather than emit a duplicate mapping key.

### 5.9 Workload Identity Security Contract

This section defines the target contract for `workload-identity` with `google` or `azure`.
It is not a claim that all existing runtime paths conform; the known gaps and
the bounded model are described below.

- The compiler grants `id-token: write` for this authentication only to jobs
  that export OTLP. Other independent job requirements MAY require that permission.
  A GitHub OIDC assertion is used only for the provider exchange, never as the
  exporter bearer token.
- Before exchange and before any authenticated export, validate every resolved
  trace, metrics, and logs destination, including imported and overridden URLs.
  Azure destinations use the selected cloud's Monitor ingestion domain; Google
  destinations use approved Google telemetry hosts. HTTP loopback is an explicit
  local-testing exception, not an Internet ingestion host.
- Send a provider bearer token only to its validated destination over HTTPS
  (or to the explicit local loopback exception). Never follow redirects with
  credentials, send origin authorization headers in proxy CONNECT requests, or
  send them through a plaintext forward proxy. The proxy itself is a separate
  trust boundary; an explicitly trusted TLS-intercepting proxy can observe
  traffic and is outside this guarantee.
- An exchange or destination-validation failure MUST NOT fall back to an
  unauthenticated export or reuse a GitHub assertion. Under `if-missing: warn`,
  disable the affected export, warn without secrets, and continue the job.
  Under `ignore`, disable it silently; under `error`, report setup failure.
  After successful setup, delivery failures MUST remain non-fatal to the
  functional job. For an Azure workload-identity token minted by gh-aw, the
  exporter MUST proactively refresh the token when its recorded expiry is
  within five minutes, using a new GitHub OIDC assertion solely for a repeated
  provider exchange. Concurrent refresh requests MUST be single-flight per
  process, and a failed refresh MUST be subject to a 30-second cooldown.
  After an HTTP 401, the exporter MUST perform at most one forced refresh and
  retry the affected export once, without repeating a retry backoff already
  applied. Refresh metadata MUST be applied only when
  the current bearer token matches the recorded hash of the gh-aw-minted token;
  only the matching `Authorization` value is replaced, and other headers and
  user-supplied `Authorization` headers MUST remain untouched. Refresh network
  requests MUST be asynchronous, time-bounded, and limited to 64 KiB responses.
  If refresh or
  retry recovery fails, the exporter MUST retain the current token, emit at
  most one warning without secrets, drop the affected export, and continue the
  functional job. It MUST NOT fall back to unauthenticated export, reuse a
  GitHub assertion as a bearer token, or perform unbounded retries. Processes
  without the GitHub OIDC request environment cannot refresh; exports that
  fail after token expiry remain subject to the same non-fatal drop behavior.
- Neither GitHub assertions nor provider tokens may appear in diagnostics,
  telemetry payloads, local mirrors, or artifacts. Mask tokens before any
  potentially observable use; do not include provider response bodies in errors.

The bounded TLA+ model in `specs/otel/WorkloadIdentity.tla` describes these
security and failure properties for both providers, including negative controls.
Its `TokenLifetime` invariant bounds Azure refresh to one proactive and one
forced refresh, limits refresh to gh-aw-minted Azure tokens in processes with
the GitHub OIDC request environment, and requires exports that still carry an
expired or rejected token to be dropped; the `ControlRefresh*` mutations and the
`WitnessRefresh`, `WitnessForcedRefresh` and `WitnessRefreshFailed` probes cover
it.
It models control decisions, not DNS, TLS, a proxy implementation, or the
behavior of child SDKs. Runtime tests and inspection are required in addition
to model checking.

With the repository-pinned TLA+ Tools jar in `TLA2TOOLS_JAR`, run
`java -cp "$TLA2TOOLS_JAR" tlc2.TLC -config WorkloadIdentity.cfg WorkloadIdentity.tla`
from `specs/otel`. The `Control*.cfg` mutations must violate their named
invariant; the `Witness*.cfg` configurations must violate `ProbeAbsent`,
demonstrating reachable scenarios rather than proving liveness.

**Known conformance gaps:** The setup span exporter now rejects Google workload-
identity trace and metrics destinations outside `telemetry.googleapis.com` and
`telemetry.<region>.rep.googleapis.com` (with HTTP loopback reserved for local
testing) before fan-out. This validation has not been established before provider
exchange or for child engines and the MCP gateway, which have independent
exporter implementations. Exchange failures still fail generated steps rather
than consistently applying `if-missing`, and downstream exporters must be
prevented from sending without the exchanged credential. Do not treat the model
as evidence that these remaining gaps have been fixed.

---

## 6. Runtime Environment and Export

### 6.1 Stable Runtime Variables

When observability is enabled, the compiler MUST make the following non-secret variables available to trusted runtime instrumentation:

| Variable | Requirement |
|---|---|
| `OTEL_SERVICE_NAME` | MUST be `gh-aw.<sanitized-workflow-id>` or `gh-aw` when no identifier is available. |
| `OTEL_RESOURCE_ATTRIBUTES` | SHOULD contain stable gh-aw resource attributes when OTLP is configured. When gateway OTLP is enabled, the MCP gateway invocation MUST inherit this value unless `sandbox.mcp.env.OTEL_RESOURCE_ATTRIBUTES` explicitly defines a value. |
| `GITHUB_AW_OTEL_TRACE_ID` | MUST contain the active gh-aw trace ID when a trace has been created. |
| `GITHUB_AW_OTEL_PARENT_SPAN_ID` | MUST contain the active setup or parent span ID when available. |
| `TRACEPARENT` | SHOULD be emitted or forwarded where child tools can consume W3C Trace Context. |
| `GH_AW_OTLP_ENDPOINTS` | SHOULD contain a compact JSON array for multi-endpoint fan-out when more than one endpoint or endpoint-local header set is configured. |
| `GH_AW_OTLP_IF_MISSING` | SHOULD contain the resolved policy when runtime setup needs it; MUST be `ignore` when the endpoint was resolved through the default fallback (§5.8) and the workflow did not explicitly configure `if-missing`. |

Future variables such as `GH_AW_OTLP_MODE`, `GH_AW_OTEL_SIGNALS`, and `GH_AW_OTEL_CAPTURE_CONTENT` MAY be added only as additive extensions.

### 6.2 OTLP Export Compatibility Variables

The trusted exporter process MAY receive `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS`, and signal-specific OTLP endpoint or header variables.

The first normalized endpoint MUST remain the primary endpoint for compatibility variables.

Compatibility variables containing credentials MUST NOT be injected into the environment of the agent command, arbitrary shell steps, generated code, or untrusted tool processes.

The JavaScript traces exporter MUST honor a non-empty `OTEL_EXPORTER_OTLP_TRACES_PROTOCOL` before `OTEL_EXPORTER_OTLP_PROTOCOL`. When neither is set, it MUST preserve `http/json` as the compatibility default. `http/protobuf` MUST encode the existing sanitized trace payload as a binary OTLP `ExportTraceServiceRequest` with `Content-Type: application/x-protobuf`, without runtime package dependencies. The selected protocol applies to every endpoint in the JavaScript fan-out. Unsupported protocols or encoding failures MUST produce an exporter diagnostic without a JSON fallback. The local JSONL mirror MUST remain raw OTLP JSON for both protocols.

`gh aw env get/update` MUST expose `default_otlp_protocol`, mapped to the standard `OTEL_EXPORTER_OTLP_PROTOCOL` Actions variable, with `http/json` and `http/protobuf` as the accepted non-null values. Null or omission MUST delete the variable at the selected scope, consistently with other managed defaults. Unless workflow `env` explicitly defines the protocol, the compiler MUST inject `${{ vars.OTEL_EXPORTER_OTLP_PROTOCOL }}` so variable changes resolve at runtime rather than compilation.

The JavaScript exporter MUST preserve complete endpoint paths ending in `/v1/traces`, including Azure Monitor DCE/DCR traces paths and query parameters. Base endpoints MUST gain `/v1/traces` before any query parameters.

### 6.3 Collector Mode (Optional)

Collector mode is RECOMMENDED for deployments that want centralized batching, retry, redaction, and credential isolation, but direct export is part of the stable compatibility contract. In Collector mode:

1. Application instrumentation MUST export to the configured Collector endpoint.
2. Vendor credentials SHOULD be held by the Collector rather than the workflow-wide environment.
3. Multi-endpoint fan-out SHOULD be performed by Collector exporters.
4. The Collector SHOULD enable batching and queued retry.
5. The Collector SHOULD apply redaction and attribute filtering before external export.

### 6.4 Direct Mode

In direct mode:

1. Exporter headers MUST be scoped to the trusted exporter helper.
2. Each configured endpoint MUST be attempted independently.
3. A failure at one endpoint MUST NOT suppress an attempt to another endpoint.
4. Export retry MUST be bounded by duration and attempt count.
5. Export failure MUST be reported through a structured diagnostic and `gh_aw.otlp.export.failures` when metrics are enabled.
6. Endpoint filtering and missing-credential safeguards MUST follow §16.6 before any endpoint is passed to the exporter.

### 6.5 Gateway Export

The MCP gateway SHOULD export to the local Collector rather than directly to an external vendor.

The gateway configuration MUST NOT embed exporter authentication headers.

When gateway OTLP is enabled, the MCP gateway invocation MUST inherit the trusted
runtime `OTEL_RESOURCE_ATTRIBUTES` value. An explicit
`sandbox.mcp.env.OTEL_RESOURCE_ATTRIBUTES` value MUST take precedence over the
inherited value. Gateway environment construction MUST emit at most one effective
mapping for `OTEL_RESOURCE_ATTRIBUTES`; this behavior MUST NOT alter the gateway's
`service.name` handling.

When direct gateway export is explicitly configured, credentials MUST be scoped to the gateway process and MUST NOT be inherited by backend tool processes.

### 6.6 Flush and Shutdown

At job completion, instrumentation MUST follow the ordered finalization sequence in §16.5 and attempt to flush buffered telemetry within a bounded timeout. Failure to flush MUST NOT replace the workflow's functional result. It MUST produce an exporter diagnostic and SHOULD increment the exporter-failure metric.

### 6.7 Semantic Convention Stability Opt-in

`OTEL_SEMCONV_STABILITY_OPT_IN` is a comma-separated list. Entries MUST be compared after trimming whitespace.

**GenAI mode** is the default. When the list does not contain `gen_ai_compat`, the runtime MUST emit the current
GenAI names and meanings defined in §9.5, §10.3 and §11.2, and MUST NOT emit the names those sections mark
"compatibility only". This mode follows OpenTelemetry semantic-conventions-genai, which is still experimental; its
output can change when those conventions change.

**Compatibility mode** is selected when the list contains `gen_ai_compat`. The runtime MUST then emit both the
compatibility names and the additive standard names, exactly as the default export did before version 0.12.0. `gen_ai_compat` takes precedence over any other
GenAI value in the list. Attributes and metrics marked "additive" MUST be emitted in both modes.

`gen_ai_v1` and OpenTelemetry's `gen_ai_latest_experimental` MUST be accepted and select GenAI mode; they are no
longer required. Other values in the list MUST be ignored by gh-aw.

Neither mode may remove, rename or change the value of any gh-aw-defined `gh-aw.*` attribute or `gh_aw.*` metric.

Making GenAI mode the default is a breaking change introduced in version 0.12.0. It supersedes the version 0.8.0
schedule, which kept compatibility mode as the default for three minor releases and six months; see
`docs/adr/` "Default to GenAI semantic conventions". Compatibility-only names remain supported through
`gen_ai_compat` and are not removed by this version. `gen_ai_compat` is deprecated: it is a migration aid, and
removing it requires a later major release, a changeset and an amendment to this section.

In compatibility mode, the export MUST be a superset of the export before §6.7 was added: every span (name, kind,
parent, status), attribute, resource attribute, metric and data point keeps its value; only clock-dependent values
may differ (T-OT-020).

#### 6.7.1 Deprecated and Superseded GenAI Notation (Informative)

**Migration status:** "Deprecated upstream" and "removed upstream" describe OpenTelemetry's conventions, not removal
from gh-aw. The legacy names and span shape below remain supported in compatibility mode (§6.7). New dashboards and
integrations should use the current notation, which is now the default. No gh-aw removal date is set by this version.

| Legacy notation | Status | Current notation and migration |
|---|---|---|
| Agent span `gh-aw.<job>.agent` (fallback `gh-aw.job.agent`), kind `CLIENT`, operation `chat`, child of the conclusion span | Legacy gh-aw agent span shape; superseded for agent invocation | In GenAI mode: `invoke_agent <gen_ai.agent.name>` (fallback `invoke_agent`), kind `INTERNAL`, operation `invoke_agent`, sibling of the conclusion span (§9.5). Update span-name, kind, operation and parent-child filters together. `chat` and `CLIENT` remain valid for actual model-client operations; they are not generally deprecated. |
| `gen_ai.system` | Deprecated upstream; compatibility only | Use `gen_ai.provider.name`. Values also change: `github_models` → `github`, `google_vertex_ai` → `gcp.gen_ai`; `anthropic` and `openai` stay unchanged. These values identify the provider, not the engine ID (§10.3). |
| `gen_ai.workflow.name` | Removed upstream; compatibility only | Use `gen_ai.agent.name` for the agent's workflow name. `gh-aw.workflow.name` remains supported and is not deprecated. |
| `gen_ai.usage.cache_creation.input_tokens` | No longer defined upstream; compatibility only | Use `gen_ai.usage.cache_write.input_tokens`, with the same count. Do not sum the two aliases. |
| `gen_ai.usage.total_tokens` | Removed upstream; compatibility only | No standard replacement attribute. Calculate totals from the desired input/output/cache components. The legacy value is the shipped input plus output count; GenAI-mode input already includes cache tokens, so the two totals are not necessarily equivalent. |
| `gen_ai.client.token.usage` and its `gen_ai.token.type` dimension | Removed upstream; compatibility only | Replace each token-type series with its dedicated counter: `input` → `gen_ai.client.inference.usage.input_tokens`, `output` → `gen_ai.client.inference.usage.output_tokens`, `input_cache_read` → `gen_ai.client.inference.usage.cache_read.input_tokens`, `input_cache_write` → `gen_ai.client.inference.usage.cache_write.input_tokens` (§11.2). The new counters do not need `gen_ai.token.type`. |
| `gen_ai.usage.input_tokens` | Retained name; changed meaning in GenAI mode | GenAI-mode input includes cache-read and cache-write tokens exactly once and is omitted when that total is unknown; compatibility input keeps the source's shipped meaning. Update token and cost calculations rather than adding cache counts to GenAI-mode input again (§10.3). |

Migrate readers to the current names before upgrading producers to a gh-aw release that defaults to GenAI mode, or
set `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_compat` on producers until readers are ready. During a mixed-mode rollout, select one
alias or metric family per record rather than summing compatibility and current output. Input-token calculations
and agent-span hierarchy need mode-aware handling because their meanings change, not just their names. Preserve
historical queries for retained legacy data; changing modes does not rewrite previous exports. Other entries
in `OTEL_SEMCONV_STABILITY_OPT_IN` can remain unchanged.

---

## 7. Context Propagation

### 7.1 Required Compatibility Context

A conforming Level 2 or Level 3 implementation MUST preserve the gh-aw compatibility context variables `GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID`.

It SHOULD also support W3C Trace Context by injecting or forwarding `traceparent` when present and valid. It MAY support `tracestate` and W3C Baggage through `baggage`.

### 7.2 Environment Carriers

Across GitHub Actions steps and jobs, the stable gh-aw carriers are `GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID`.

The implementation SHOULD emit `TRACEPARENT` where child tools can consume W3C Trace Context. It MAY also emit `TRACESTATE` when non-empty and `BAGGAGE` when non-empty.

When both gh-aw carriers and W3C carriers are present, they MUST describe the same active trace context. New W3C carriers MUST NOT replace or suppress the gh-aw carriers under the v0.4.0 compatibility baseline.

### 7.3 Workflow Root Context

The workflow orchestration layer SHOULD create or resolve a valid root `SpanContext` before additive full-duration job spans are created.

When a root context is created for an additive pipeline root span, it SHOULD contain a 16-byte trace ID, an 8-byte span ID for the pipeline root span, trace flags, and optional trace state.

The corresponding pipeline root span MAY be exported as an additive Level 3 feature. A trace that uses the existing gh-aw setup/conclusion span model is still conforming at Level 1 or Level 2.

### 7.4 Cross-Job Propagation

Each job MUST receive enough context to correlate built-in spans for the workflow run.

A full-duration job span MAY be created as a child of a pipeline root span as an additive Level 3 feature.

The compiler SHOULD propagate `TRACEPARENT` when possible and MUST preserve the existing `GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID` propagation path.

### 7.5 Intra-Job Propagation

After an additive full-duration job span is started, downstream steps that create child operations SHOULD receive the current job span context.

A setup child span MUST NOT be used as the parent of the entire job unless the setup child span actually remains open for the entire job duration.

### 7.6 Child Workflows and Dispatch

A dispatched or reusable child workflow SHOULD continue the trace when the parent invocation causally waits for or coordinates the child.

The parent SHOULD pass `traceparent`, and MAY pass `tracestate` and `baggage`, through the supported workflow-call context.

If the child is asynchronous and the parent operation does not remain active, the child workflow root SHOULD start a new trace with a span link to the parent context.

### 7.7 HTTP, JSON-RPC, and MCP

W3C Trace Context SHOULD be injected into HTTP requests when transport permits.

MCP over Streamable HTTP SHOULD use the HTTP carrier.

MCP over stdio or another non-HTTP transport SHOULD use a documented protocol carrier or process-level context handoff that preserves the complete span context.

An MCP client span and MCP server span SHOULD have a valid parent-child or link relationship according to the active transport conventions.

#### 7.7.1 Backend Service Requests

Token-broker exchanges and invalidation, admission (including gateway admission and conclusion delivery), and safe-output authorization requests use the following correlation fields:

| Carrier | Field | Contract |
|---|---|---|
| HTTP header | `traceparent` | W3C version-00 context from valid current `GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID`, with locally controlled sampling. Admission establishes a trace when absent and uses a distinct span ID for each HTTP attempt; other clients omit invalid or incomplete context. |
| HTTP header | `baggage` | A single `cicd.pipeline.task.name=<encoded-job-id>` member whenever nonempty `GITHUB_JOB` is available. Use W3C Baggage with OpenTelemetry's CI/CD task-name key. |
| JSON body | `job_id` | The original nonempty `GITHUB_JOB` string, JSON-encoded without percent-encoding. Omit only when job context is unavailable. |

Header sanitization MUST percent-encode the UTF-8 bytes of the job name using `encodeURIComponent` or an equivalent W3C-compatible encoder. In particular, whitespace, controls (including CR/LF), non-ASCII characters, commas, semicolons, equals signs, double quotes, backslashes, and literal percent signs MUST NOT appear unencoded in the baggage value. Do not strip or replace these characters: percent-decoding MUST recover the original job name. For example, job `safe outputs/review` produces `baggage: cicd.pipeline.task.name=safe%20outputs%2Freview` and JSON `"job_id": "safe outputs/review"`.

Clients MUST NOT forward arbitrary incoming `TRACEPARENT`, `tracestate`, baggage, or exporter credentials to these services. Correlation headers MUST NOT be sent to the GitHub OIDC issuer, and context propagation MUST NOT enable telemetry export. Baggage extraction does not automatically add span attributes; backend instrumentation must explicitly record `cicd.pipeline.task.name` if needed.

Logical job IDs, baggage, and trace identifiers are diagnostic metadata, not signed GitHub job-execution identities or authorization bindings. They MUST NOT replace verification of signed job-level claims such as `check_run_id`. For safe-output authorization, `job_id` is outside the invocation and its `request_digest`; existing digest and logical invocation semantics are unchanged. Closed backend request schemas MUST allow `job_id`, and gateway admission MUST echo it unchanged like the other request members.

### 7.8 Invalid Context

An invalid incoming `traceparent` MUST be ignored and MUST NOT be partially reused.

The implementation SHOULD emit a structured warning without including the full invalid header value.

---

## 8. Resource and Instrumentation Identity

### 8.1 Required Resource Attributes

Level 1 and Level 2 `gh-aw` telemetry MUST preserve the stable gh-aw resource attributes already emitted by the compiler and JavaScript helpers. Standard OpenTelemetry resource attributes MAY be added as aliases.

Stable resource attributes include:

| Attribute | Type | Requirement |
|---|---|---|
| `service.name` | string | REQUIRED. `gh-aw.<workflow-id>` or `gh-aw`. |
| `service.version` | string | REQUIRED when the CLI version or commit is known. |
| `gh-aw.workflow.name` | string | REQUIRED when the workflow name is known; otherwise SHOULD be `unknown`. |
| `gh-aw.repository` | string | REQUIRED when repository identity is available. |
| `gh-aw.run.id` | string | REQUIRED for traces and logs. MUST NOT be emitted for metrics. |
| `github.run_id` | string | REQUIRED when GitHub run ID is available. |
| `gh-aw.engine.id` | string | RECOMMENDED when an engine ID is known. |

The following standard resource attributes are additive and RECOMMENDED. They MUST NOT replace a value already
supplied through `OTEL_RESOURCE_ATTRIBUTES`. §8.3 still removes them from metrics.

| Attribute | Value |
|---|---|
| `cicd.pipeline.name` | GitHub Actions workflow name (`GITHUB_WORKFLOW`). |
| `cicd.pipeline.run.id` | Same value as `github.run_id`. |
| `cicd.pipeline.run.url.full` | Same value as the run URL attribute. |
| `cicd.pipeline.task.name` | Same value as `github.job`. |
| `vcs.provider.name` | `github`. |
| `vcs.repository.url.full` | `${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}`. |
| `vcs.ref.head.name` | Same value as `github.ref_name`. |
| `vcs.ref.head.revision` | Same value as `github.sha`. |
| `deployment.environment.name` | Same value as `deployment.environment`. In compatibility mode (§6.7) both are emitted; in GenAI mode only `deployment.environment.name` is emitted. |

For gateway telemetry, inherited `OTEL_RESOURCE_ATTRIBUTES` remains the
authoritative resource-attribute input unless the workflow explicitly supplies
`sandbox.mcp.env.OTEL_RESOURCE_ATTRIBUTES`. An explicit gateway value MUST NOT be
replaced by the inherited value.

### 8.2 GitHub Compatibility Attributes

Custom GitHub attributes MAY be emitted for compatibility, including repository, run ID, run attempt, run URL, event name, ref, SHA, workflow ref, actor ID, runner OS, runner architecture, runner name, and runner environment.

Where a standard OpenTelemetry attribute exists, the standard attribute MAY be emitted as an alias. The existing `gh-aw.*` or `github.*` attribute MUST remain available during version 0.4.x.

### 8.3 Metric Resource Cardinality

A metric provider MUST NOT attach the per-run `cicd.pipeline.run` entity or equivalent unique run attributes.

Workflow run IDs, job run IDs, trace IDs, span IDs, commit SHAs, pull-request or issue numbers, actor IDs, item URLs, and conversation IDs MUST NOT be metric resource attributes or metric dimensions. There is no run-ID opt-in for metrics.

The JavaScript metric resource MAY copy only `gh-aw.repository`, `gh-aw.engine.id`, `gh-aw.workflow.name`, `github.event_name`, and `github.job` from `OTEL_RESOURCE_ATTRIBUTES`. Other resource attributes, including run IDs, MUST be dropped.

### 8.4 Instrumentation Scope

Telemetry emitted by the core runtime MUST use instrumentation scope name `gh-aw` and scope version equal to the `gh-aw` version or commit identifier.

Gateway telemetry SHOULD use a gateway-specific scope such as `gh-aw-mcpg`.

In GenAI mode (§6.7), the core runtime SHOULD set the instrumentation scope `schemaUrl` to
`https://opentelemetry.io/schemas/1.45.0` on trace and metric payloads.

---

## 9. Trace Model

### 9.1 General Rule

One GitHub Actions workflow run SHOULD be represented as one trace when the run is synchronously coordinated as one execution.

The trace MAY contain a recorded pipeline root span as an additive Level 3 feature. It is conforming for Level 1 and Level 2 implementations to use the existing setup, conclusion, agent, and custom-span model without a separate recorded root span.

### 9.2 Compatibility Hierarchy and Additive Root Model

The stable compatibility model includes built-in setup and conclusion spans for jobs, optional agent spans, MCP gateway spans when configured, and custom spans emitted through `otlp.cjs` or `send_otlp_span.cjs`.

An implementation MAY add the following OpenTelemetry-native hierarchy as a Level 3 extension:

```text
RUN <workflow>                                  SERVER
├── <job: activation>                          INTERNAL
│   ├── gh-aw.job.setup                        INTERNAL
│   ├── activation work                        INTERNAL
│   └── gh-aw.job.finalize                     INTERNAL
├── <job: agent>                               INTERNAL
│   ├── gh-aw.job.setup                        INTERNAL
│   ├── invoke_agent <agent>                   INTERNAL
│   │   ├── chat <model>                       CLIENT
│   │   └── execute_tool <tool>                INTERNAL or CLIENT
│   └── gh-aw.job.finalize                     INTERNAL
└── <job: safe_outputs>                        INTERNAL
    ├── apply safe outputs                     INTERNAL
    └── gh-aw.job.finalize                     INTERNAL
```

Setup and finalization MAY remain represented by the existing setup and conclusion spans. They MAY be represented as span events on future job spans when their duration is negligible or not independently useful.

A finalization span or event SHOULD occur after the operations it summarizes. New finalization spans or events MUST NOT be the parent of an earlier agent or model operation.

### 9.3 Pipeline Root Span

A pipeline root span, when emitted, SHOULD cover the workflow-run interval known to the implementation, SHOULD use span kind `SERVER`, SHOULD be named `RUN <pipeline-name>` when the name is low cardinality, and SHOULD set `cicd.pipeline.result` when the result is known.

An additive pipeline root span SHOULD set `ERROR` status and `error.type` when the pipeline fails due to an error. It SHOULD leave status `UNSET` on success rather than setting `OK` solely to restate success.

### 9.4 Job Spans

Each additive GitHub Actions job span SHOULD cover the measured job lifetime, SHOULD use span kind `INTERNAL`, and SHOULD be a child of the pipeline root span or an explicitly documented orchestration span.

Each additive job span SHOULD include `cicd.pipeline.task.name`, `cicd.pipeline.task.run.id`, `cicd.pipeline.task.run.result` when known, and `cicd.pipeline.task.run.url.full` when available.

Each additive job span SHOULD set `ERROR` status and `error.type` when the task fails due to an error.

### 9.5 Agent Invocation Spans

An in-process agent invocation, when emitted as a new dedicated span:

- SHOULD use `gen_ai.operation.name = "invoke_agent"`;
- SHOULD use span kind `INTERNAL`;
- SHOULD be named `invoke_agent <agent-name>` when a low-cardinality name is available;
- SHOULD include `gen_ai.agent.name` and `gen_ai.agent.version` when available;
- SHOULD contain child spans for model, retrieval, planning, memory, and tool operations.

A remote hosted-agent invocation SHOULD use span kind `CLIENT` according to the applicable GenAI agent semantic convention.

The built-in agent span (`hasDedicatedAgentSpan`) MUST set `gen_ai.agent.name` to the workflow name and
`gen_ai.provider.name` (§10.3), and MUST set `error.type` (§10.3) when the agent failed, timed out or was cancelled.

**Legacy span notation (superseded for agent invocation; see §6.7.1):** In compatibility mode (§6.7), the built-in agent span keeps its shipped shape for compatibility: name `gh-aw.<job>.agent`,
kind `CLIENT`, parent the job conclusion span, and `gen_ai.operation.name = "chat"`.

In GenAI mode (§6.7, the default), the built-in agent span MUST be named `invoke_agent <gen_ai.agent.name>` (or `invoke_agent`
when no name is known), MUST use kind `INTERNAL` and `gen_ai.operation.name = "invoke_agent"`, and MUST have the
same parent as the job conclusion span. The job conclusion span MUST NOT then carry `gen_ai.operation.name`,
`gen_ai.response.finish_reasons` or token usage. When no dedicated agent span is emitted, the agent job conclusion
span carries those attributes and uses `gen_ai.operation.name = "invoke_agent"`.

### 9.6 Model Operation Spans

Each additive logical model operation span SHOULD be a separate child span of the agent or workflow operation, SHOULD use span kind `CLIENT`, and SHOULD set the applicable `gen_ai.operation.name`, such as `chat`, `generate_content`, `embeddings`, or `text_completion`.

Each model operation span SHOULD set `gen_ai.provider.name` when the operation calls a GenAI provider, SHOULD include `gen_ai.request.model` when known, SHOULD include `gen_ai.response.model` when returned, and SHOULD include input and output token attributes when provided by the provider.

Built-in gh-aw spans that carry `gen_ai.system` MUST also carry `gen_ai.provider.name`. `gen_ai.system` and
`gen_ai.usage.total_tokens` are compatibility only: they MUST be emitted in compatibility mode and MUST NOT be
emitted in GenAI mode (§6.7).

### 9.7 Tool and MCP Spans

A tool executed directly in the agent process SHOULD use span name `execute_tool <tool-name>`, `gen_ai.operation.name = "execute_tool"`, `gen_ai.tool.name`, and span kind `INTERNAL`.

An MCP client tool call SHOULD use `mcp.method.name`, `gen_ai.operation.name = "execute_tool"`, `gen_ai.tool.name` when known, and span kind `CLIENT`.

The corresponding MCP server span SHOULD use span kind `SERVER`.

When an existing GenAI tool span can be reliably enriched with MCP attributes, instrumentation SHOULD avoid creating a duplicate logical tool span.

### 9.8 HTTP and Backend Spans

HTTP client and server operations SHOULD follow applicable OpenTelemetry HTTP semantic conventions.

A gateway backend invocation SHOULD use `CLIENT` span kind when it represents an outbound request.

Internal policy evaluation, routing, filtering, and DIFC processing SHOULD use `INTERNAL` spans or events.

### 9.9 Span Names and Links

Span names MUST be low cardinality and MUST NOT contain run IDs, commit SHAs, issue or pull-request numbers, user input, prompt text, URLs with unbounded paths or query strings, or error messages.

Span links SHOULD be used instead of parent-child relationships when outcome evaluation occurs substantially after the originating run, an asynchronous child workflow starts after the parent span has ended, one operation is causally related to several originating operations, or preserving the original parent would create false temporal containment.

---

## 10. Span and Event Contracts

### 10.1 Pipeline Root Attributes

| Attribute | Type | Requirement |
|---|---|---|
| `cicd.pipeline.result` | string | RECOMMENDED when known for additive pipeline root spans. |
| `cicd.pipeline.action.name` | string | RECOMMENDED; use `RUN`. |
| `gh-aw.run.attempt` | string | RECOMMENDED; retains the shipped `GITHUB_RUN_ATTEMPT` string (§17). |
| `gh-aw.run.actor` | string | OPTIONAL; MUST NOT be a metric dimension. |
| `gh-aw.event_name` | string | RECOMMENDED when known. |
| `gh-aw.staged` | boolean | RECOMMENDED when applicable. |

### 10.2 Job Attributes

| Attribute | Type | Requirement |
|---|---|---|
| `cicd.pipeline.task.name` | string | RECOMMENDED for additive full-duration job spans. |
| `cicd.pipeline.task.run.id` | string | RECOMMENDED for additive full-duration job spans. |
| `cicd.pipeline.task.run.result` | string | RECOMMENDED when known. |
| `cicd.pipeline.task.run.url.full` | string | RECOMMENDED when available. |
| `gh-aw.job.name` | string | REQUIRED when a built-in gh-aw job span knows the job name. |
| `gh-aw.error.count` | int | RECOMMENDED at job completion. |
| `gh-aw.warning.count` | int | RECOMMENDED at job completion. |
| `gh-aw.output.item_count` | int | RECOMMENDED at job completion. |
| `gh-aw.engine.id` | string | RECOMMENDED for agent jobs. |

### 10.3 Model Attributes

Copilot BYOK setup and conclusion spans SHOULD include `server.address` when a configured
provider endpoint is present and successfully normalized. The compiler MUST propagate the
configured endpoint through `GH_AW_INFO_GENAI_ENDPOINT` to the setup, create-info, and
script-cleanup runtime paths. Generated GitHub Actions expressions MUST resolve before runtime
normalization.

The runtime normalizer MUST accept only HTTP(S) URLs or IP literals. It MUST remove URL
credentials, port, path, query, and fragment components before producing `server.address`.
Invalid or unparseable values, including unresolved `${{` expressions, MUST be omitted. This
attribution is additive and data-minimized; it MUST NOT include credentials, paths, queries,
fragments, or ports.

This requirement does not add outbound W3C trace-context propagation. Forwarding `traceparent`
or `tracestate` to the configured BYOK endpoint remains out of scope pending support in
`github/gh-aw-firewall`.

| Attribute | Type | Requirement |
|---|---|---|
| `gen_ai.operation.name` | string | REQUIRED on GenAI operation spans, except where §9.5 prohibits it on the agent conclusion span. |
| `gen_ai.provider.name` | string | REQUIRED when the engine is known. Values: `copilot` → `github`, `claude` → `anthropic`, `codex` → `openai`, `gemini` → `gcp.gen_ai`; any other engine ID is used unchanged. For Copilot BYOK inference (`COPILOT_PROVIDER_BASE_URL`, connector inference or a provider override), the compiler-resolved provider MUST be used instead. The auth provider is `AWF_AUTH_PROVIDER` from `engine.env` when set, otherwise `engine.auth.provider`. With `COPILOT_PROVIDER_BASE_URL`: `azure.ai.openai` for Azure endpoints or `azure` provider type/auth, `anthropic` for the Anthropic provider type, otherwise `openai` (any other auth provider, such as `gcp`, only selects authentication and does not change the value). Expression-valued endpoints (for example `${{ secrets.ENDPOINT }}`) cannot be inspected at compile time, so an Azure endpoint supplied that way reports `openai` unless `COPILOT_PROVIDER_TYPE` is `azure` or the auth provider is `azure`. For a provider override without a base URL: `azure.ai.openai` when the auth provider is `azure`, otherwise the declared provider (`azure` → `azure.ai.openai`, `anthropic` → `anthropic`, `gcp`/`gemini`/`google` → `gcp.gen_ai`), otherwise `openai`; `gen_ai.system` then uses `az.ai.openai` for `azure.ai.openai` and the provider value otherwise. |
| `gen_ai.system` | string | **Deprecated upstream; compatibility only.** Use `gen_ai.provider.name`; provider value changes are listed in §6.7.1. In compatibility mode, REQUIRED on built-in agent spans when the engine mapping is known. Not deprecated by gh-aw in this version. |
| `gen_ai.agent.name` | string | REQUIRED on the built-in agent span (§9.5), including an agent conclusion span acting as the agent span; the workflow name. |
| `gen_ai.request.model` | string | CONDITIONALLY REQUIRED when available. |
| `gen_ai.response.model` | string | RECOMMENDED when returned. |
| `gen_ai.response.finish_reasons` | string[] | RECOMMENDED when returned. |
| `gen_ai.usage.input_tokens` | int | RECOMMENDED when returned. In compatibility mode, the raw sum the source reports (shipped meaning). In GenAI mode it MUST include cache-read and cache-write tokens once (§11.2), and MUST be omitted when that is unknown. |
| `gen_ai.usage.output_tokens` | int | RECOMMENDED when returned. |
| `gen_ai.usage.cache_read.input_tokens` | int | RECOMMENDED when applicable. |
| `gen_ai.usage.cache_write.input_tokens` | int | RECOMMENDED when applicable. Additive. |
| `gen_ai.usage.cache_creation.input_tokens` | int | **Superseded upstream; compatibility only.** Use `gen_ai.usage.cache_write.input_tokens`, with the same value (§6.7.1). |
| `gen_ai.usage.total_tokens` | int | **Removed upstream; compatibility only.** Input plus output, excluding cache; no standard replacement attribute. See §6.7.1 before deriving totals from GenAI-mode input. |
| `gen_ai.usage.reasoning.output_tokens` | int | RECOMMENDED when applicable. |
| `gen_ai.workflow.name` | string | **Removed upstream; compatibility only.** Use `gen_ai.agent.name` (§6.7.1). |
| `error.type` | string | CONDITIONALLY REQUIRED on the agent span and agent conclusion span when the agent did not succeed: `timeout`, `cancelled` or `agent_failed`. |

For built-in agent telemetry, `gen_ai.response.finish_reasons` and token usage attributes SHOULD be on the built-in agent span or, when no dedicated agent span is emitted, the agent conclusion span. In GenAI mode (§6.7) with a dedicated agent span, they MUST NOT be present on the conclusion span (§9.5).

When no agent or triggering workflow conclusion is available, a failure inferred from the agent's nonzero exit
code or output errors MUST also set `error.type = "agent_failed"` on the agent spans and agent-duration metric.
A triggering workflow's failure alone MUST NOT classify the agent invocation as failed.

#### 10.3.1 Model-Routing Observation Attributes

When `usage/aw_session.jsonl` contains a valid `routing.observation` event as defined by
[T-UAS-094], the conclusion runtime MUST project that event onto the
`gh-aw.conclusion.conclusion` span:

| Attribute | Type | Requirement |
|---|---|---|
| `gh-aw.model_routing.observation.outcome` | string | REQUIRED when the valid observation is present. The value MUST be `success`, `failure`, or `skip`. |
| `gh-aw.model_routing.observation.skip_reason` | string | REQUIRED only when `gh-aw.model_routing.observation.outcome` is `skip`. The value MUST be `cancelled`, `infrastructure`, `rate_limited`, `pair_mismatch`, or `unknown_evidence`. It MUST be absent for `success` and `failure`. |

The projected event MUST have collector provenance and conclusion phase as required by
[T-UAS-094]. When multiple collector/conclusion `routing.observation` events appear,
the implementation MUST evaluate the last collector/conclusion event and fail closed
(omitting both attributes) if that final event is invalid, matching the Go and JS
session readers.

If the session file is missing, unreadable, malformed, untrusted, or contains no valid
collector/conclusion `routing.observation` event, the implementation MUST omit both
attributes. It MUST NOT synthesize `skip` or any `skip_reason` from missing or invalid
evidence.

These attributes MUST be emitted only on `gh-aw.conclusion.conclusion`. They MUST NOT
be emitted on setup, agent, model, tool, gateway, or other non-conclusion spans.

This projection MUST NOT add metric instruments or metric dimensions. The provenance,
verdict vocabulary, and evidence semantics remain governed by [T-UAS-094].

#### 10.3.2 Model-Selection Provenance and Adaptive Routing Attributes

The agent job conclusion span MAY include the following additive attributes when
validated evidence is available:

| Attribute | Type | Requirement |
|---|---|---|
| `gh-aw.model_routing.selection_source` | string | OPTIONAL. The value MUST be `router` or `fallback`. |
| `gh-aw.model_routing.fallback_reason` | string | OPTIONAL. MAY be emitted only when `selection_source` is `fallback`. The value MUST match `[A-Za-z0-9_.:-]{1,64}`. |
| `gh-aw.model_routing.adaptive.role` | string | OPTIONAL. The value MUST be `serve`, `test`, `probe`, or `ordinary`. |
| `gh-aw.model_routing.adaptive.reason` | string | OPTIONAL. The value MUST be one of `summary_missing`, `invalid_evidence`, `selection_rejected`, `router_fallback`, `incumbent_chosen`, `incumbent_switched`, `no_challenger`, `all_suspended`, `explore_denied`, `attempt_not_first`, `share_taken`, `no_turn`, `probe_due`, or `challenger_hopeful_clears_need`. |
| `gh-aw.model_routing.adaptive.selection_differs` | boolean | OPTIONAL. MAY be emitted only when a protected live AWF receipt matches the selected model and effort and records the ordinary selection for comparison. |
| `gh-aw.model_routing.adaptive.explore_reason` | string | OPTIONAL. The value MUST be one of `clear`, `rerun`, `earlier_run_unsaved`, `stale_run`, `listing_incomplete`, `listing_failed`, `before_reset`, `older_definition`, `unexplained_runs`, `ineligible`, `routing_disabled`, `state_unreadable`, `summary_path_unavailable`, `summary_too_large`, or `summary_write_failed`. |
| `gh-aw.model_routing.model_list_attempts` | int | OPTIONAL. The positive integer count of AWF provider model-list requests represented by protected AWF proxy-log evidence. Values that are missing, non-integer, non-positive, unsafe, or otherwise invalid MUST be omitted. |
| `gh-aw.model_routing.model_list_result` | string | OPTIONAL. The bounded identifier describing the model-list result, such as `loaded`, `empty`, `error`, or `auth_rejected`. The value MUST match `[A-Za-z0-9_.:-]{1,64}`; invalid or unavailable values MUST be omitted. |

These adaptive routing attributes replace the former learning namespace without
dual emission. Dashboards querying spans across the cutover can read both
namespaces; new spans have no mode attribute. Custom span attributes MUST NOT
set these four reserved keys.

These attributes MUST be emitted only on `gh-aw.agent.conclusion`. They MUST
NOT be emitted on the dedicated agent span, setup span, model span, tool span,
gateway span, downstream job span, or any other span.

Selection provenance MUST be derived from a trusted model-selection record for
the selection stage in a protected AWF log. Adaptive routing attributes require
a valid exploration reason from the trusted prepare step. Receipt-derived
values MUST come from protected AWF logs and be bound to the current workflow
run and attempt. Legacy observe receipts MUST NOT contribute values.
Agent-authored session content, writable `firewall-audit-logs`, malformed
records, invalid vocabulary values, missing evidence, untrusted paths, and
evidence that cannot be bound to the current run or attempt MUST NOT produce
attributes.

The `model_list_attempts` and `model_list_result` attributes MUST be derived
only from protected AWF model-routing proxy logs. Agent-authored session
content, writable firewall-audit logs, and other untrusted evidence MUST NOT
supply either attribute. The attributes MAY be emitted when the run stopped
before model selection, provided the protected failure record contains valid
model-list evidence.

An implementation MUST omit an individual attribute whose value fails validation
or whose required evidence is absent. It MUST NOT repair, infer, synthesize, or
substitute a value from untrusted evidence. `fallback_reason` MUST be omitted
unless the validated selection source is `fallback`; it MUST be omitted for a
`router` selection.

These attributes MUST NOT create metric instruments, metric dimensions, log
records, events, or attributes on other spans. Their emission MUST remain
best-effort and MUST NOT cause workflow failure.

### 10.4 Tool and MCP Attributes

| Attribute | Type | Requirement |
|---|---|---|
| `gen_ai.operation.name` | string | REQUIRED for tool spans; use `execute_tool`. |
| `gen_ai.tool.name` | string | REQUIRED when known. |
| `mcp.method.name` | string | REQUIRED on MCP spans. |
| `mcp.session.id` | string | RECOMMENDED when present; MUST NOT be a metric dimension. |
| `mcp.protocol.version` | string | RECOMMENDED when known. |
| `jsonrpc.request.id` | string | OPTIONAL; MUST NOT be captured when omitted or null. |
| `rpc.response.status_code` | int | RECOMMENDED when present. |
| `http.request.method` | string | REQUIRED on HTTP spans when applicable. |
| `http.response.status_code` | int | CONDITIONALLY REQUIRED when a response is received. |

Tool arguments and results are opt-in sensitive content and MUST follow Section 15.

### 10.5 Error Recording

When an operation ends in error, the span MUST set status `ERROR`, `error.type` MUST contain a predictable low-cardinality type, and an exception event SHOULD be recorded when an exception object is available.

Exception messages MUST be redacted before export. Stack traces MAY be recorded in logs or exception events when authorized.

Successful operations SHOULD leave span status `UNSET` unless an applicable semantic convention requires otherwise.

### 10.6 Lifecycle Events

The following span events MAY be used on job or agent spans: `gh_aw.job.setup.completed`, `gh_aw.job.finalization.started`, `gh_aw.agent.retry`, `gh_aw.model.retry`, `gh_aw.policy.decision`, and `gh_aw.export.failure`.

Event attributes MUST comply with the same privacy and cardinality rules as span attributes.

### 10.7 Content Attributes

`gen_ai.input.messages`, `gen_ai.output.messages`, `gen_ai.system_instructions`, `gen_ai.tool.call.arguments`, and `gen_ai.tool.call.result` MUST NOT be emitted by default.

When full content capture is enabled, content attributes MUST use the schemas required by the applicable GenAI convention, MUST be redacted before export, SHOULD be truncated according to a documented limit, MUST NOT contain credentials, and MUST NOT be copied into metric attributes.

### 10.8 Eval Results

Completed BinEval records MUST produce `eval.result` events on
`gh-aw.evals.conclusion`, with `gh-aw.eval.id`, normalized `gh-aw.eval.answer`
(`YES`, `NO`, or `UNKNOWN`), and the model when available. Summary attributes
MUST include `gh-aw.evals.count`, `yes`, `no`, and `unknown` under the
`gh-aw.evals.` prefix.

A valid not-evaluated marker MUST instead emit `gh-aw.evals.status =
not_evaluated` and the bounded `gh-aw.evals.reason_code`, both on the span and
an `eval.status` event. When available, the marker's configured Decisions model
ID MUST be included as `gh-aw.eval.model` on both the span and status event.
It MUST NOT fabricate answer records or unknown-answer
counts. Free-form questions, reasons, and error text MUST NOT be included in
these result events.

---

## 11. Metrics Contract

### 11.1 General Requirements

Metrics SHOULD be used for aggregate monitoring across runs when a Level 3 implementation adds metrics.

Metric dimensions MUST be bounded and operationally useful.

An implementation MUST NOT use trace IDs, span IDs, run IDs, job IDs, commit SHAs, actor IDs, issue numbers, pull-request numbers, conversation IDs, raw model responses, error messages, or URLs as metric dimensions by default.

Derived rates such as acceptance rate, waste rate, failure rate, and zero-touch rate SHOULD be computed by the backend from counters rather than emitted as per-run span attributes or gauges.

### 11.2 Standard Metrics

A Level 3 implementation SHOULD emit applicable standard CI/CD metrics, including `cicd.pipeline.run.duration`, `cicd.pipeline.run.active`, `cicd.pipeline.run.errors`, and `cicd.worker.count` when worker inventory is observable.

A Level 3 implementation SHOULD emit `gen_ai.client.operation.duration` only for instrumented model-client
operations other than inference and agent invocation, as the GenAI conventions require.

A Level 3 implementation SHOULD emit the delta counters `gen_ai.client.inference.usage.input_tokens`,
`gen_ai.client.inference.usage.output_tokens`, `gen_ai.client.inference.usage.cache_read.input_tokens` and
`gen_ai.client.inference.usage.cache_write.input_tokens` (unit `{token}`) when the corresponding counts are
available. Each data point MUST carry `gen_ai.operation.name = "chat"`, `gen_ai.provider.name` and
`gen_ai.token.modality` (`unknown` when the modality cannot be determined), and SHOULD carry `gen_ai.request.model`
when known. The input counter MUST include cache-read and cache-write tokens exactly once, using each usage
record's `input_tokens_include_cache` or else the AI-credits provider default; when unknown it MUST be omitted. A zero or unavailable value MUST NOT be
recorded.

A Level 3 implementation SHOULD emit `gen_ai.invoke_agent.duration` (histogram, unit `s`) for each built-in agent
span, with explicit bucket boundaries `[0.1, 0.2, 0.4, 0.8, 1.6, 3.2, 6.4, 12.8, 25.6, 51.2, 102.4, 204.8, 409.6,
900, 1800, 3600, 7200, 14400, 43200, 86400]`. Each data point MUST carry `gen_ai.operation.name = "invoke_agent"`
and SHOULD carry `gen_ai.agent.name`, `gen_ai.request.model` when known, and `error.type` when the agent did not
succeed.

**Removed upstream; compatibility only:** `gen_ai.client.token.usage` with `gen_ai.token.type` (§6.7). It has been removed from the
OpenTelemetry GenAI conventions and is superseded by the four `gen_ai.client.inference.usage.*` counters above.
This version does not deprecate the compatibility metric in gh-aw.
The per-token-type replacement mapping and double-counting precautions are in §6.7.1.

If an engine exports its own `gen_ai.client.inference.usage.*` for the agent job, the runtime MUST NOT also emit
them for that run (D11).

### 11.3 gh-aw Metrics

A Level 3 implementation SHOULD emit the following custom metrics:

| Metric | Instrument | Unit | Description |
|---|---|---|---|
| `gh_aw.agent.turns` | Histogram | `{turn}` | Agent turns per completed agent invocation. |
| `gh_aw.workflow.output.items` | Counter | `{item}` | Safe output items produced. |
| `gh_aw.adoption.evaluations` | Counter | `{evaluation}` | Outcome evaluations grouped by bounded result and item type. |
| `gh_aw.adoption.resolution.duration` | Histogram | `s` | Time from item creation to terminal resolution. |
| `gh_aw.adoption.zero_touch` | Counter | `{item}` | Accepted items requiring no recorded human interaction. |
| `gh_aw.otlp.export.failures` | Counter | `{failure}` | Failed export attempts grouped by endpoint class and failure class. |
| `gh_aw.ai.credits.usage` | Counter | `{credit}` | AI credits consumed when a stable credit definition exists. |

### 11.4 Metric Dimensions and Exemplars

Custom metric dimensions MAY include workflow name, job category, engine ID, GenAI provider, requested model, operation name, pipeline result, outcome result, safe-output type, deployment environment, error type, and endpoint class.

Values MUST be normalized and bounded.

Metric implementations SHOULD attach exemplars containing trace and span context when supported by the SDK and backend. The JavaScript metrics exporter attaches an exemplar when a valid trace and span context is available.

### 11.5 Default-on Job Metrics

Built-in job metrics MUST be enabled by default when OTLP is configured. The effective `GH_AW_OTEL_METRICS` value MUST be the workflow-defined value when present, otherwise the `GH_AW_OTEL_METRICS` Actions variable, otherwise `true`. Only the literal value `true` enables metrics; `false` opts out. `gh aw env` MUST manage this Actions variable through the `default_otel_metrics` key, accepting only `true` or `false`. When enabled and the job conclusion step runs, it MUST emit the applicable metrics below. Collection is best-effort: runner loss or a hard cancellation that prevents the conclusion step can prevent that job's metrics from being emitted.

| Metric | Instrument | Unit | Data-point attributes | Description |
|---|---|---|---|---|
| `gh_aw.job.duration` (`gh_aw.run.duration` compatibility alias) | Histogram | `s` | `gh-aw.job.name`, `gh-aw.workflow.name`, `cicd.pipeline.task.run.result`, `gh-aw.engine.id`, `gen_ai.request.model` when available | Wall-clock job duration; the legacy `run` name does not change its job-level scope. |
| `gh_aw.job.errors` (`gh_aw.run.errors` compatibility alias) | Counter | `{job}` / `{run}` | `gh-aw.job.name`, `gh-aw.workflow.name`, `cicd.pipeline.task.run.result` | One failed, timed-out, or cancelled job. |
| `gen_ai.client.token.usage` (compatibility only, §6.7; the `gh_aw.tokens.*` aliases are kept in both modes and omit `gen_ai.token.type` in GenAI mode) | Counter | `{token}` | `gh-aw.job.name`, `gh-aw.workflow.name`, `gen_ai.token.type`, `gen_ai.request.model`, `gh-aw.engine.id` when available | Input, output, cache-read, or cache-write tokens for jobs with their own model usage data. |
| `gen_ai.client.inference.usage.input_tokens` | Counter | `{token}` | `gen_ai.operation.name`, `gen_ai.provider.name`, `gen_ai.token.modality`, `gen_ai.request.model` when available, `gh-aw.job.name`, `gh-aw.workflow.name` | Input tokens **including** cache read and write, once (`agent_usage.json` `input_tokens_inclusive`). Additive. |
| `gen_ai.client.inference.usage.output_tokens` | Counter | `{token}` | same as above | Output tokens. Additive. |
| `gen_ai.client.inference.usage.cache_read.input_tokens` | Counter | `{token}` | same as above | Cache-read input tokens. Additive. |
| `gen_ai.client.inference.usage.cache_write.input_tokens` | Counter | `{token}` | same as above | Cache-write input tokens. Additive. |
| `gen_ai.invoke_agent.duration` | Histogram | `s` | `gen_ai.operation.name`, `gen_ai.agent.name`, `gen_ai.request.model` when available, `error.type` on failure, `gh-aw.job.name`, `gh-aw.workflow.name` | Duration of the built-in agent span; §11.2 buckets. Additive. |
| `gh_aw.agent.turns` | Histogram | `{turn}` | `gh-aw.job.name`, `gh-aw.workflow.name` | Turns per agent invocation when reported. |
| `gh_aw.tool_calls` | Counter | `{call}` | `gh-aw.job.name`, `gh-aw.workflow.name`, `gh-aw.tool.status` | Tool executions grouped by status. |
| `gh_aw.workflow.output.items` (`gh_aw.safe_outputs` compatibility alias) | Counter | `{item}` | `gh-aw.job.name`, `gh-aw.workflow.name`, `gh-aw.safe_output.type` | Safe-output items produced. |
| `gh_aw.ai.credits.limit_exceeded` | Counter | `{event}` | `gh-aw.job.name`, `gh-aw.workflow.name` | AI-credit limit exceeded, when known. |
| `gh_aw.ai.credits.rate_limit_errors` | Counter | `{event}` | `gh-aw.job.name`, `gh-aw.workflow.name` | AI-credit rate-limit errors, when known. |
| `gh_aw.otlp.export.failures` | Counter | `{failure}` | `gh-aw.job.name`, `gh-aw.workflow.name`, `gh-aw.otlp.endpoint.class`, `gh-aw.otlp.failure.class` | Failed endpoint exports after bounded retry. |

The aliases in parentheses carry the same observations as the canonical metric; dashboards SHOULD use either the canonical name or its alias, not sum both.

`gh_aw.job.duration` and `gh_aw.job.errors` describe individual job measurements. They are job-granularity extensions, not aliases for the workflow-run `cicd.pipeline.run.duration` and `cicd.pipeline.run.errors` metrics in §11.2. The `gen_ai.client.inference.usage.*` counters are the standard token metrics; `gen_ai.client.token.usage` is kept in compatibility mode (§6.7) for deployed dashboards. Dashboards MUST NOT sum the two, because `gen_ai.client.inference.usage.input_tokens` includes cache tokens and `gen_ai.client.token.usage{gen_ai.token.type=input}` does not. Safe-output items use the existing `gh_aw.workflow.output.items` name.

All built-in counters and histograms MUST use delta temporality. The JavaScript custom metric API uses the same temporality.

The runtime MUST export metrics to `/v1/metrics` using the configured OTLP endpoint list and per-endpoint headers. Metrics MUST honor a non-empty `OTEL_EXPORTER_OTLP_METRICS_PROTOCOL` before `OTEL_EXPORTER_OTLP_PROTOCOL`, MUST default to OTLP/HTTP JSON, and with `http/protobuf` MUST encode the sanitized payload as a binary `ExportMetricsServiceRequest` (`Content-Type: application/x-protobuf`) without runtime package dependencies. Unsupported protocols or encoding failures MUST produce an exporter diagnostic and count as export failures without a JSON fallback. Protobuf `partialSuccess.rejected_data_points` MUST be handled like its JSON equivalent. Export failures MUST NOT fail the workflow. Every emitted payload MUST be mirrored to `/tmp/gh-aw/otel-metrics.jsonl` before remote export. The mirror MUST NOT be written when metrics are disabled and MUST be included in the unified agent artifact only when the effective runtime value is `true`.

Metric resource attributes and dimensions MUST be bounded and MUST NOT include run IDs, repository URLs, commit SHAs, actor IDs, or other per-run identity. Token counters MUST be emitted only by jobs with their own model usage data to avoid downstream double counting. Compatibility aliases are additive and retain the original issue-requested names.

---

## 12. Logs Contract

### 12.1 Structured Logs

Exported logs, when added as a Level 3 feature, SHOULD be structured OpenTelemetry log records or records that can be losslessly transformed into them.

Each log SHOULD include timestamp, observed timestamp when applicable, severity, event name or stable body template, resource attributes, instrumentation scope, trace ID and span ID when a current span exists, and bounded structured attributes.

### 12.2 Required Log Categories

A Level 3 implementation SHOULD produce structured logs for exporter failures and retries, invalid or missing trace context, model-client errors, malformed model or tool output, policy and guardrail decisions, MCP protocol errors, artifact and mirror write failures, and outcome-evaluation diagnostics.

Recommended event names include `gh_aw.export.failure`, `gh_aw.export.retry`, `gh_aw.context.invalid`, `gh_aw.agent.error`, `gh_aw.model.error`, `gh_aw.tool.error`, `gh_aw.policy.decision`, `gh_aw.adoption.evaluation`, and `gh_aw.mirror.write_failure`.

### 12.3 Correlation

A log emitted during a traced operation SHOULD include the active trace ID and span ID when the logging API supports correlation.

A standalone log related to a previous workflow run SHOULD include the source run ID as a log attribute and MAY include a span link representation supported by the backend. It MUST NOT fabricate an active parent-child relationship.

### 12.4 Sensitive Logs

Log bodies and attributes MUST NOT contain OTLP headers, tokens, credentials, complete prompts or responses without explicit authorization, complete tool arguments or results without explicit authorization, unredacted private source code, or unbounded stack traces or payloads.

Log messages SHOULD use stable templates, with variable data placed in structured attributes after redaction.

### 12.5 Opt-in Compact Unified Session Logs

The compiler MUST inject `GH_AW_OTLP_LOGS_ENABLED` and
`GH_AW_OTLP_LOGS_MAX_BYTES` from their same-named GitHub Actions variables.
Session-log export MUST remain disabled unless the enable value is exactly
`true`. An unset byte limit MUST default to 65536; a configured limit MUST be a
positive safe integer. Invalid configuration MUST warn without exporting.

The conclusion job MUST export only the persisted, publication-redacted compact
unified session, with at most 128 events and 16 KiB of projected JSONL.
Export MUST additionally omit repository, workflow/run/session/agent identity,
refs, SHAs, memory identity, branches and filesystem paths. Current secret and
exporter-header masks MUST be applied. Operational metadata and trace
correlation MAY remain; this profile does not guarantee irreversible anonymity.
Full session artifacts MUST remain unchanged.

Each retained event MUST be an OTLP structured log body under instrumentation
scope `gh-aw.session`, with `gh-aw.session.event_type` as a log attribute.
Records MUST include the workflow trace ID when valid and MUST omit the span
ID. Buffered events are correlated with the workflow trace, not the conclusion
setup span. Export MUST use the existing endpoint list and isolated per-endpoint
headers, posting to `/v1/logs` instead of `/v1/traces`. A trailing signal path
MUST be replaced, not duplicated.

The serialized UTF-8 JSON request MUST NOT exceed `GH_AW_OTLP_LOGS_MAX_BYTES`
per endpoint. Whole low-priority records MUST be omitted to meet the limit,
using the same retention ranking as the compact serializer: format/workflow
metadata, final outcomes, safe-output execution evidence and promoted failures,
guardrail/grader results, retry diagnostics, per-step usage, then successful
memory updates.
Equal-priority records MUST prefer earlier evidence, and retained records MUST
remain in source order. The source serializer MUST consider late essential
records within its scan budget even after compact output limits are reached.
Resource attributes MUST report compact version, included/omitted event counts,
oversized source lines, scan truncation and overall truncation, including
size-induced omissions. When size or scan limits discard evidence, the exporter
MUST issue a GitHub Actions warning explicitly identifying the export as partial.
If no record fits, the exporter MUST warn and skip the
request. Export failures MUST NOT fail the workflow, and unchanged credentials
MUST NOT be retried after authorization failures.

### 12.6 Custom Metric API

When `GH_AW_OTEL_METRICS` is exactly `true`, the setup action MUST expose
`logMetric(name, value, options)` alongside `logSpan`. The API MUST support
counters, gauges, and histograms; counters MUST use monotonic delta sums, and
each histogram call MUST record one observation. `options` MAY specify `type`
(default `gauge`), `unit`, `description`, bounded attributes, and explicit
histogram buckets.

Custom metric calls MUST allow no more than eight attributes per series, no more
than 100 unique series per process, and no attribute key or string value longer
than 128 characters. Attribute keys identifying runs, jobs, traces, spans,
commits, users, actors, issues, pull requests, conversations, or URLs MUST be
rejected. Callers MUST NOT encode per-run identifiers in other attribute values.
Metric names MUST match the OpenTelemetry instrument name syntax
(`^[A-Za-z][A-Za-z0-9_.\-/]{0,254}$`), units MUST be printable ASCII of at most
63 characters, and descriptions MUST NOT exceed 1023 characters. Calls whose
name, unit, description, or string attribute values contain known credential
formats or configured secret values MUST be dropped with a warning. Before
mirroring and export, metric names, units, descriptions, and string attribute
values MUST also be redacted for known credential formats and configured secret
values.

`logMetric()` MUST use the configured OTLP endpoints and headers, mirror its
payload before remote export, sanitize attribute values, and remain non-fatal:
invalid metrics and export failures MUST NOT throw or fail the workflow. Calls
MUST be no-ops when metrics are disabled.

---

## 13. Adoption Evaluation

### 13.1 Separate Evaluation Execution

Outcome evaluation runs through `gh aw logs --adoption` after the source workflow. With `--adoption-dir`, the command writes its existing observation JSONL and a separate unified-session supplement, `adoption-session-<runID>.jsonl`, containing `lifecycle.adoption` events. Delivery, adoption, and survival remain separate fields; `acceptanceKind: fallback_delivery` is not a verified human decision. The command does not emit outcome spans. A downstream exporter that converts these events to OpenTelemetry SHOULD create its own trace.

It MUST NOT extend the original workflow trace across hours or days when doing so would create false temporal containment.

### 13.2 Source Correlation

The source workflow's compact OTLP session logs include allowlisted `safe_output.execution` delivery-time evidence. A downstream exporter processing `lifecycle.adoption` events SHOULD create a distinct `gh-aw.adoption.evaluate` span and MUST NOT extend the source workflow trace across the later evaluation. Each outcome-evaluation span SHOULD contain a span link to the originating workflow root context when that context was persisted.

When a full span context is unavailable, the evaluation span SHOULD include `gh-aw.adoption.source_run_id`, `gh-aw.adoption.source_workflow`, and `gh-aw.adoption.repo`.

Use `gh-aw.adoption.repo`; no generic lifecycle attribute aliases are defined.

### 13.3 Evaluation Span and Metrics

The span SHOULD be named `gh-aw.adoption.evaluate` and use `INTERNAL` span kind.

It SHOULD include `gh-aw.adoption.type`, `gh-aw.adoption.result`, `gh-aw.adoption.source_run_id`, `gh-aw.adoption.source_workflow`, and `gh-aw.adoption.repo`.

Map `outputType`, `adoptionState`, `sourceRunId`, `sourceWorkflow`, and `repository` from `lifecycle.adoption.data` to those corresponding attributes. `adoptionCoverage`, `acceptanceKind`, and `humanVerified` MAY be separate span attributes; delivery fields MUST remain distinct and MUST NOT be substituted for `gh-aw.adoption.result`.

`gh-aw.adoption.result` SHOULD use the lifecycle taxonomy in
`specs/safe-output-lifecycle.md`: `accepted`, `rejected`, `pending`, `lifecycle`,
`not_applicable`, or `unknown`. Coverage and acceptance kind remain separate.

URLs and item identifiers MUST NOT be metric dimensions.

The implementation MAY emit aggregate outcome values as metrics described in Section 11.3.

A daily or fleet summary span MAY exist as a traceable batch-processing operation. If metrics are implemented, aggregate counts and rates SHOULD be emitted as metrics rather than relying only on summary spans.

---

## 14. Local Mirrors and Artifacts

### 14.1 Mirror Requirement

A Level 2 Runtime Instrumentation implementation MUST preserve the local telemetry mirror behavior for built-in gh-aw JavaScript span exporters.

The default path MUST be `/tmp/gh-aw/otel.jsonl`.

### 14.2 Mirror Record Format

Each line of `/tmp/gh-aw/otel.jsonl` MUST remain one complete JSON object containing the raw OTLP/HTTP JSON export fragment currently emitted by gh-aw helpers, including `resourceSpans` for trace payloads.

A versioned envelope for traces, metrics, logs, or diagnostics MAY be added only as an additive companion format. It MUST either use a separate file or support both the raw OTLP/JSON line format and the envelope format during a documented migration period.

### 14.3 Write and Artifact Safety

Mirror writes MUST occur before remote export success is assumed.

A remote export failure MUST NOT delete or truncate previously written mirror data.

Mirror-write failure MUST produce a structured diagnostic but SHOULD NOT fail the functional workflow.

The mirror writer MUST create parent directories with restrictive permissions, MUST use append-safe writes, SHOULD tolerate concurrent writers, MUST NOT write exporter credentials, MUST apply the same content-capture and redaction policy as remote export, and SHOULD rotate or bound file size.

When telemetry artifacts are uploaded, the artifact SHOULD contain `otel.jsonl` and no secret headers or credentials. As of the removal in PR #32280, gh-aw does not produce a runtime-specific companion mirror file for Copilot CLI spans.

For AWF-sandboxed runs with OTLP configured, the compiler MUST exclude OTLP endpoint and header variables from the agent, engine, and detection steps when the effective AWF version is v0.25.3 or later, which supports `--exclude-env`. For older effective AWF versions, the builder skips `--exclude-env`, so these variables MAY remain available in the sandbox; the exclusion requirement does not apply. This requirement applies only to AWF-sandboxed runs. Unsandboxed runs are not subject to the exclusion, and Copilot CLI spans MAY be exported directly when CLI telemetry is enabled and endpoint configuration is available; this does not guarantee export. In the supported sandbox case, Copilot CLI does not receive the collector endpoint or headers and its spans are not exported to the OTLP backend. It still receives `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES` (see ADR-34450), and `TRACEPARENT`. The helper artifact is not a complete trace inventory; see the [Copilot CLI sandbox note](../docs/src/content/docs/reference/open-telemetry.mdx#copilot-cli-spans-in-awf-sandboxed-runs). A manifest containing schema version, signal counts, byte sizes, and redaction mode MAY be added as an optional companion file.

---

## 15. Security and Privacy

### 15.1 Secret Handling

Exporter headers and credentials MUST be masked before any diagnostic output; MUST NOT appear in telemetry records, artifacts, generated gateway JSON, or job summaries; SHOULD be short-lived and least-privilege; and SHOULD be held by a Collector or trusted exporter helper rather than workflow-global environment variables.

In direct-export mode (`observability.otlp.mode: direct`), implementations MUST treat `OTEL_EXPORTER_OTLP_HEADERS` and equivalent header sources as secret material, MUST redact header values before writing any mirror/artifact/diagnostic record, and MUST NOT copy raw header values or credential-bearing header keys into span attributes, span events, logs, or metric attributes.

### 15.2 Content Defaults and Redaction

Raw prompts, model responses, system instructions, retrieved documents, source code, tool arguments, and tool results MUST NOT be captured by default.

Hashes, lengths, counts, content types, and classification labels MAY be captured when they cannot be used to reconstruct sensitive content.

A Level 3 implementation MUST provide a redaction stage before remote export and artifact upload. Redaction MUST cover known secret formats, authorization headers, bearer tokens, GitHub tokens, private keys, passwords, connection strings, and configured repository-specific patterns.

Direct personal identifiers and other PII MUST NOT be captured by default, except for operational identifiers expressly permitted by §15.4. The current exporter includes actor and actor-ID values in remote span payloads; §15.4 permits these when operationally necessary and authorized and does not require their redaction. Redacting those permitted identifiers is a proposed follow-up tracked by **T-OT-013**, not a current guarantee.

### 15.3 Attribute Limits

The implementation MUST define and enforce limits for attribute count per record, attribute value length, event count per span, link count per span, log-body size, captured content size, and local mirror size.

Truncation SHOULD be indicated with a boolean or count attribute that does not reveal the removed content.

### 15.4 User, Repository, and Untrusted Values

User IDs, actor names, repository names, and item identifiers MAY be recorded in traces and logs when operationally necessary and authorized. They MUST NOT be metric dimensions by default.

Untrusted input MUST NOT control span names, metric names, metric dimension keys, exporter endpoints without policy validation, exporter headers, resource attribute keys, or log event names.

Untrusted values MAY be recorded only after validation, redaction, and bounded-length enforcement.

---

## 16. Reliability and Failure Handling

### 16.1 Non-Fatal Observability

Once valid configuration has been established, telemetry export failure SHOULD NOT change a successful functional workflow into a failed workflow.

`if-missing: error` applies to missing mandatory setup values, not transient delivery failure.

Section 16.6 specifies the required handling for exporter, mirror, and bounded-shutdown-flush failures. **T-OT-012** tracks remaining conformance-test coverage and does not claim that every failure case is currently tested.

### 16.2 Retry and Queueing

Transient failures SHOULD use exponential backoff with jitter.

Retry MUST be bounded by maximum attempts, maximum elapsed time, and workflow shutdown deadline.

Permanent failures MUST NOT be retried indefinitely.

Collector mode SHOULD use a sending queue when implemented. Queue overflow SHOULD be observable through Collector or `gh-aw` internal telemetry.

### 16.3 Partial Fan-Out Failure

For N configured endpoints, the exporter MUST attempt each eligible endpoint independently.

Partial success MUST be represented in diagnostics and metrics without discarding successful deliveries.

### 16.4 Sampling

Sampling decisions SHOULD be propagated through W3C trace flags when W3C Trace Context is present.

Child instrumentation MUST honor the parent sampling decision unless an explicitly documented OpenTelemetry sampling policy applies.

Metrics and critical security logs SHOULD remain available even when traces are sampled out.

### 16.5 Shutdown Ordering

Job finalization MUST use this sequence:

1. Finish functional work and record the workflow result.
2. Record result attributes and events, then end built-in child spans.
3. Sanitize and append eligible local mirror records before attempting remote delivery.
4. Flush each eligible endpoint within the bounded retry and shutdown deadlines.
5. Emit bounded exporter diagnostics, including partial fan-out and flush failures.

When an additive pipeline root span is emitted, it SHOULD end only after the workflow result and all known job results are available. An exporter failure MUST NOT replace the functional result.

### 16.6 Fail-Closed Safeguards

The following requirements apply to every runtime span emitter that consumes `GH_AW_OTLP_ENDPOINTS`, including setup, conclusion, outcome, and MCP gateway spans:

| Condition | Required behavior |
|---|---|
| Default endpoint is absent and `if-missing` resolves to `ignore` | Treat OTLP as unconfigured; do not make a network request. |
| Default endpoint has a non-empty URL but its headers secret is empty | The default-credentials check MUST fail the workflow job with a diagnostic identifying the missing headers secret. Every runtime emitter MUST also omit the endpoint before network fan-out when the effective `if-missing` policy is `ignore`. |
| Endpoint configuration is invalid or contains an empty URL | Exclude the entry before export; do not interpret an invalid entry as successful delivery. |
| Payload is ready for export | Sanitize it and append the eligible local mirror record before remote delivery. |
| Multiple endpoints are configured | Attempt each eligible endpoint independently; a failure at one endpoint MUST NOT suppress another endpoint's attempt or erase successful delivery. |
| Export or bounded shutdown flush fails | Record a bounded diagnostic, do not report the failed delivery as successful, preserve prior mirror data, and do not fail already-completed functional work. |
| Headers contain credentials | Keep credentials scoped to trusted exporters and out of mirrors, artifacts, diagnostics, and untrusted processes. |

Endpoint resolution and credential filtering MUST complete before fan-out. Eligible endpoint requests MAY run concurrently; retries remain bounded per endpoint. The ordered export/fan-out/finalization contract is in §6.4 and §16.5.

The CLI outcome evaluator currently emits JSON/JSONL and has no OTLP exporter. OTLP unavailability therefore MUST NOT change its classification or suppress its output; any downstream exporter is responsible for preserving those records on export failure. See the [Safe-output Lifecycle Specification](safe-output-lifecycle.md#existing-command-integration).

---

### Tracked Follow-ups (Non-normative)

The following items track coverage and possible future requirements; they do not add current implementation guarantees. Section 16.6 remains the normative exporter-failure contract.

| Safeguard | Follow-up | Status |
|---|---|---|
| **OTEL-SG-01 — Exporter failure tests** | Complete coverage for bounded-shutdown-flush failures in addition to the existing non-2xx, exhausted-retry, and mirror-write failure tests. | Partial; tracked by [T-OT-012](#1712-concrete-span-attribute-contract-cases). |
| **OTEL-SG-02 — Identifier redaction** | If redaction of authorized §15.4 identifiers is adopted, add payload and mirror tests before claiming the guarantee. | Proposed; tracked by [T-OT-013](#1712-concrete-span-attribute-contract-cases). |
| **OTEL-SG-03 — Google workload-identity destinations** | **Owner:** OTel runtime maintainers. Apply host validation before provider exchange and across child-engine and MCP gateway exporters. The setup span exporter fan-out filter is covered by the [§17.1.A Google workload-identity destinations tests](#1711a-required-coverage-map-current-tests). | Partial; exchange ordering and independent exporters remain unverified. |
| **OTEL-SG-04 — Google exchange failure policy** | **Owner:** OTel workflow maintainers. Apply `if-missing: error`, `warn`, and `ignore` consistently, and prevent unauthenticated downstream export after exchange failure. | Open; follow-up required. |

### Sync Notes

Sections 15.2 and 16.1/16.6 define the privacy and delivery contracts; §17.1.A maps existing implementation tests, while §17.1.2 distinguishes current coverage from tracked follow-ups. Changes to content capture, redaction, mirrors, exporter retries, fan-out, or shutdown behavior MUST update the corresponding test mapping. Revalidate the shipped compatibility contract with `make validate-otel-contract`. The 2026-12-06 v0.10.0 version-reference sync was checked with this target and passed.

On 2026-12-12, §17.3 was synced to the current compiler source and the historical compatibility baseline was clarified. On 2026-12-26, `make validate-otel-contract` failed before the contract tests: `specs/otel/generate_attributes.mjs` could not find the work-queue committed-operation names because it expects a literal `telemetryTransitions = []string{...}` declaration, while `pkg/workqueue/telemetry.go` derives the values from `runtimeEnums["TelemetryTransition"]`. Revalidation remains pending.

---

## 17. Compliance Testing

A conforming implementation MUST provide automated tests for every applicable REQUIRED compatibility behavior.

Tests MUST validate semantic output rather than only source-code structure.

OTLP tests SHOULD decode exported payloads and assert resource, scope, span, attribute, status, event, and context fields that are implemented by the claimed conformance level.

### 17.1 Required Compatibility Tests

Level 1 and Level 2 compatibility validation MUST cover the following behaviors:

| Area | Required coverage |
|---|---|
| Frontmatter schema | `observability.otlp.endpoint`, `headers`, `if-missing`, `attributes`, `resource-attributes`, and `github-app` are accepted or rejected according to Section 5. |
| Compiler environment | The compiler emits `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS` when configured, `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES`, `GH_AW_OTLP_ENDPOINTS`, `GITHUB_AW_OTEL_TRACE_ID`, `GITHUB_AW_OTEL_PARENT_SPAN_ID`, and `TRACEPARENT` according to Sections 6 and 7. |
| Header secrecy | OTLP headers are masked before diagnostics and are absent from generated gateway JSON, job summaries, telemetry records, and artifacts. |
| Backend request correlation | Token-broker, admission, conclusion, gateway admission and safe-output authorization preserve valid current trace context and send JSON `job_id`; job baggage is HTTP-safe, percent-decodable, and isolated from OIDC issuance and arbitrary inherited metadata. |
| Default fallback credentials | A default endpoint without its headers secret fails the credential check, and runtime exporters do not send it unauthenticated when the effective `if-missing` policy is `ignore`. |
| Endpoint fan-out | Multiple endpoints are preserved in declaration order, first endpoint compatibility is retained, and one endpoint failure does not suppress attempts to other endpoints. |
| Local mirror | `/tmp/gh-aw/otel.jsonl` remains raw OTLP/HTTP JSON lines with `resourceSpans`; it is not replaced by an envelope-only format. |
| Built-in spans | Setup and conclusion spans preserve shipped names; the built-in agent span follows §9.5 for the selected §6.7 mode; stable `gh-aw.*`, `github.*`, and GenAI attributes are preserved. |
| GenAI compatibility | With `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_compat`, built-in gh-aw spans continue to emit `gen_ai.system`, `gen_ai.usage.total_tokens`, `gen_ai.usage.cache_creation.input_tokens` and `gen_ai.workflow.name`, and the built-in agent span keeps its shipped name, kind and parent. They also emit the additive standard names. |
| GenAI default | Without `gen_ai_compat` (unset, `gen_ai_v1`, `gen_ai_latest_experimental` or other values), compatibility-only names are absent and the agent span follows §9.5. |
| Privacy defaults | Raw prompts, model responses, system instructions, source content, tool arguments, and tool results are not captured by default. |
| Non-fatal export | Telemetry export and mirror failures do not replace the workflow's functional result after valid setup. |
| Azure workload-identity recovery | Azure tokens refresh within the five-minute expiry skew; refresh is single-flight; failed refreshes observe the 30-second cooldown; one forced refresh/retry is permitted after HTTP 401; managed-token hash matching leaves user `Authorization` headers unchanged; masking and fail-open behavior are preserved. |
| Google workload-identity destinations | The setup span exporter rejects unapproved trace and metrics destinations before fan-out; HTTP is accepted only for literal loopback testing destinations. |

### 17.1.A Required Coverage Map (current tests)

The following table maps each required-coverage row above to concrete tests in the
current repository.

| Required coverage area | Named tests |
|---|---|
| Frontmatter schema | `pkg/parser/schema_test.go`: `TestValidateMainWorkflowFrontmatterWithSchemaAndLocation_OTLPGitHubAppImplicitOIDC`, `TestValidateMainWorkflowFrontmatterWithSchemaAndLocation_OTLPCustomAttributes`, `TestValidateMainWorkflowFrontmatterWithSchemaAndLocation_OTLPResourceAttributes`, `TestValidateMainWorkflowFrontmatterWithSchemaAndLocation_OTLPGitHubAppPermissionsRejected` |
| Compiler environment | `pkg/workflow/otel_observability_formal_test.go`: `TestFormal_ServiceNameFormation`, `TestFormal_InvalidIfMissingFallsBackToDefault`; `pkg/workflow/observability_otlp_test.go`: `TestInjectOTLPConfig`, `TestInjectOTLPConfig_MultipleEndpoints`, `TestInjectOTLPConfig_OTLPHeadersField`, `TestInjectOTLPConfig_CustomAttributes` |
| Endpoint and header normalization | `pkg/workflow/feature/observability/otel_observability_formal_test.go`: `TestFormal_EndpointFormNormalization`, `TestFormal_IfMissingPolicyValidation`, `TestFormal_HeaderMapDeterminism`, `TestFormal_StaticDomainExtraction`, `TestFormal_ExpressionProducesNoAllowlistEntry`, `TestFormal_TopLevelHeadersApplyToStringFormOnly`, `TestFormal_EmptyURLEntriesDiscarded`, `TestFormal_StringHeaderFormPreservedForNonSentry`, `TestFormal_NilAndEmptyHeadersYieldEmptyString`, `TestFormal_AbsentObservabilityProducesNoEndpoints`; `pkg/workflow/feature/observability/observability_otlp_test.go`: `TestOTLPMetricsHeadersUseMetricsDestination` |
| Google workload-identity destinations | `actions/setup/js/send_otlp_span.test.cjs`: `rejects Google workload-identity destinations outside approved hosts before fan-out`, accepts approved global and regional hosts and literal loopback, and preserves a valid trace destination with an explicitly empty metrics URL |
| Header secrecy | `pkg/workflow/feature/observability/otel_observability_formal_test.go`: `TestFormal_SentryAuthHeaderRewrite`; `pkg/workflow/observability_otlp_mask_script_test.go`: `TestMaskOTLPHeadersScript`, `TestMaskOTLPAttributesScript` |
| Backend request correlation | `actions/setup/js/send_otlp_span.test.cjs`: `service request correlation`; `token_broker.test.cjs`, `check_admission.test.cjs`, `conclusion_admission.test.cjs`, `check_gateway_admission.test.cjs`, `safe_output_authorization.test.cjs`: request header and payload assertions |
| Default fallback credentials | `pkg/workflow/observability_otlp_default_credentials_script_test.go`: `TestCheckOTLPDefaultCredentialsScript` (including `endpoint without headers fails`); `actions/setup/js/send_otlp_span.test.cjs`: `it("drops an endpoint with a URL but no headers to avoid unauthenticated export", ...)` |
| Endpoint fan-out | `pkg/workflow/feature/observability/otel_observability_formal_test.go`: `TestFormal_FanOutPreservesDeclarationOrder`; `actions/setup/js/send_otlp_span.test.cjs`: `it("continues to other endpoints when one fails", ...)` |
| Local mirror | `pkg/workflow/otel_observability_formal_test.go`: `TestFormal_MirrorPathConstant`; `actions/setup/js/otel_contract.test.cjs`: `it("preserves customer-facing raw OTLP JSONL and GenAI compatibility attributes", ...)` |
| Built-in spans | `actions/setup/js/otel_contract.test.cjs`: `it("preserves customer-facing raw OTLP JSONL and GenAI compatibility attributes", ...)` |
| GenAI compatibility | `actions/setup/js/otel_contract.test.cjs`: `it("preserves customer-facing raw OTLP JSONL and GenAI compatibility attributes", ...)` |
| Privacy defaults | `pkg/workflow/otel_observability_formal_test.go`: `TestFormal_SecretRefResourceAttributeRejected`; `actions/setup/js/send_otlp_span.test.cjs`: `it("redacts span attribute values whose keys match sensitive patterns", ...)`, `it("redacts sensitive keys in span event attributes", ...)` |
| Non-fatal export | `actions/setup/js/send_otlp_span.test.cjs`: `it("warns (does not throw) when server returns non-2xx status on all retries", ...)`, `it("warns (does not throw) when fetch rejects on all retries", ...)`, `it("does not throw when appendFileSync fails", ...)` |
| Azure workload-identity recovery | `actions/setup/js/exchange_otlp_azure_workload_identity.test.cjs`, `actions/setup/js/otlp_azure_token_refresh.test.cjs`, and `actions/setup/js/send_otlp_span.test.cjs`: proactive refresh within the five-minute skew, single-flight refresh, 30-second failed-refresh cooldown, one forced refresh/retry after HTTP 401, managed-token hash matching, preservation of user authorization headers, masking, and fail-open telemetry behavior. |
| Resource and instrumentation invariants | `pkg/workflow/feature/observability/otel_observability_formal_test.go`: `TestFormal_CustomAttributesResourceAttributesIndependent`, `TestFormal_MergePrecedenceBaseWinsOverOverride`, `TestFormal_MergeOfEmptyMapsYieldsNil`; `actions/setup/js/otlp_metrics.test.cjs`: `keeps metric resource attributes to stable low-cardinality identity`, `rejects unbounded custom metric attributes without throwing`, `caps unique custom metric series per process`. |
| Built-in metrics | `actions/setup/js/otlp_metrics.test.cjs`: `builds the duration, error, token, tool-call, and safe-output metrics`, `counts cancelled conclusions as job errors`, `records metric endpoint failures locally and exports the failure counter to healthy endpoints`; `actions/setup/js/send_otlp_span.test.cjs`: `emits built-in metrics only when GH_AW_OTEL_METRICS is enabled`. |

The repository enforcement entry point for these checks is `make validate-otel-contract`. This target MUST remain focused on the customer-facing compatibility contract rather than all possible OTEL-related tests.

`make validate-otel-conformance` stages the pinned GenAI model, its core semantic-convention dependency,
and the typed built-in gh-aw/GitHub/runner extensions in `actions/setup/js/fixtures/genai/extensions.yaml`.
It retains the upstream GenAI definitions, content schemas and advice policies. Weaver's native V2 checks
and dependency-attribute lookup validate the complete mixed telemetry without filtering extension findings;
unknown attributes, incorrect types, metric units/instruments and GenAI requirements remain errors.
The registry regression tests exercise both accepted mixed telemetry and rejected mutations before the
live OTLP scenarios run. Generated models, coverage and reports stay in `OTEL_CONFORMANCE_REPORT_DIR`.

### 17.1.1 Test ID Stubs: Level 1 Compliance

The following test IDs are stubs for Level 1 (Stable Configuration and Export) compliance tests. Implementations MUST provide tests that correspond to each stub before claiming Level 1 conformance.

| Test ID | Area | Description |
|---------|------|-------------|
| **T-OT-001** | Compiler config | Compiler accepts `observability.otlp.endpoint` with a valid HTTPS URL and emits `OTEL_EXPORTER_OTLP_ENDPOINT` in the generated workflow environment; when the main workflow declares `observability.otlp: false`, it emits no compiler-managed OTLP environment or credential references. |
| **T-OT-002** | Compiler config | Compiler rejects `observability.otlp.endpoint` set to a non-HTTPS URL when `if-missing: block` is configured, producing a descriptive validation error. |
| **T-OT-003** | Endpoint normalization | When multiple endpoints are declared, the compiler preserves them in declaration order and retains the first endpoint in the `OTEL_EXPORTER_OTLP_ENDPOINT` variable for backward compatibility. |
| **T-OT-004** | OTLP export | The runtime JavaScript helper defaults to valid OTLP/HTTP JSON and supports binary OTLP/HTTP protobuf selected through the standard protocol environment variables. Both POST to the configured traces endpoint and recognize a successful 200 response as accepted. Protobuf conformance for traces and metrics is compared byte-for-byte with the official OpenTelemetry SDK protocol types in CI. |
| **T-OT-005** | Trace context | The compiler injects `GITHUB_AW_OTEL_TRACE_ID`, `GITHUB_AW_OTEL_PARENT_SPAN_ID`, and `TRACEPARENT` into the generated workflow environment when OTLP observability is enabled, and does not inject compiler-managed values when the main workflow declares `observability.otlp: false`. |
| **T-OT-006** | Local mirrors | The runtime helper writes each exported span as a raw OTLP/HTTP JSON line with a `resourceSpans` key to `/tmp/gh-aw/otel.jsonl`; the file format MUST NOT be an envelope-only summary. |
| **T-OT-007** | Compiler config | `observability.otlp.headers` entries are emitted as `OTEL_EXPORTER_OTLP_HEADERS` in `key=value,key=value` format and are masked in diagnostics, job summaries, and artifacts. |

### 17.1.2 Concrete Span-Attribute Contract Cases

At minimum, the automated compliance suite SHOULD include the following
attribute-level checks mapped directly to Section 10 requirements:

| Test ID | Attribute requirement | Expected value | Verification method |
|---------|------------------------|----------------|---------------------|
| **T-OT-008** | §10.2 `gh-aw.job.name` on built-in job spans | The setup span includes `gh-aw.job.name` equal to the GitHub Actions job name | Decode `/tmp/gh-aw/otel.jsonl` or captured OTLP payloads and assert the setup span attribute value exactly matches the workflow job name |
| **T-OT-009** | §10.3 `gen_ai.provider.name` (and, in compatibility mode, `gen_ai.system`) on built-in agent spans | A known engine emits the §10.3 provider value | Run a workflow with a built-in agent span, decode exported spans, and assert `gen_ai.provider.name` equals the mapped value and, in compatibility mode, `gen_ai.system` is also present |
| **T-OT-010** | §13.3 `gh-aw.adoption.type` on optional downstream outcome-evaluation spans | Exported outcome spans preserve the safe-output type being evaluated | Feed `.adoption[].items[]` from `gh aw logs --adoption --json` to the downstream exporter under test and assert `gh-aw.adoption.type` matches the evaluated manifest item type; not a built-in CLI export |
| **T-OT-011** | §17 Backward-compatibility: v0.3.0 fields present in v0.4.0 export | All span attribute keys that were present in v0.3.0 (`gh-aw.*`, `github.*`, `gen_ai.system`, `gen_ai.usage.total_tokens`, `OTEL_EXPORTER_OTLP_ENDPOINT`, built-in setup/conclusion span names) **MUST** also be present in a v0.4.0 export at the same semantic positions | This test applies to compatibility-mode exports (`gen_ai_compat`, §6.7). Produce a v0.4.0 compliant export from the current implementation; compare the set of attribute keys against the v0.3.0 attribute inventory (defined in Version 0.3.0 change-log entry in Section 19); assert no v0.3.0 attribute has been removed or renamed; assert no built-in span name has changed |
| **T-OT-012** | §16.6 Exporter-failure test coverage | Non-2xx responses, exhausted network retries, mirror-write failures, and bounded-shutdown-flush failures preserve the completed workflow result and do not report failed delivery as successful | Existing tests cover non-2xx responses, exhausted retries, and mirror-write failures; add a bounded-shutdown-flush failure case to complete coverage |
| **T-OT-013** | Proposed stricter §15.2 identifier redaction | If the contract changes to redact authorized §15.4 identifiers, those values are absent from remote payloads, mirrors, artifacts, and diagnostics; metric-dimension restrictions remain | Proposed only; current payload tests expect authorized actor identifiers, and mirror redaction is not guaranteed. Add payload and mirror tests before adopting this requirement |
| **T-OT-014** | §9.5 agent identity | The built-in agent span has `gen_ai.agent.name` = workflow name and, on failure, `error.type` ∈ {`timeout`,`cancelled`,`agent_failed`} | `send_otlp_span.test.cjs` |
| **T-OT-015** | §11.2 standard GenAI metrics | `gen_ai.client.inference.usage.*` carry the required attributes, input includes cache tokens, zero values are not recorded, and `gen_ai.invoke_agent.duration` uses the §11.2 buckets | `otlp_metrics.test.cjs` |
| **T-OT-016** | §6.7 GenAI mode | By default (unset) and with `gen_ai_v1` or `gen_ai_latest_experimental`, the agent span is `invoke_agent <name>`, `INTERNAL`, a sibling of the conclusion span; compatibility-only names and metrics are absent; scope `schemaUrl` is set | `send_otlp_span.test.cjs`, `otlp_metrics.test.cjs` |
| **T-OT-017** | §8.1 standard resource attributes | `cicd.*`, `vcs.*` and `deployment.environment.name` are present and do not override `OTEL_RESOURCE_ATTRIBUTES`; §8.3 drops them from metrics | `send_otlp_span.test.cjs`, `otlp_metrics.test.cjs` |
| **T-OT-018** | §6.7, §9.5, §10.5, §11.2 conformance | Built-in telemetry exported over OTLP to Weaver live-check with semantic-conventions-genai at the §18.1 commit has no undeclared violations in GenAI mode; in compatibility mode, every finding is declared with a reason | `actions/setup/js/fixtures/genai/`, `scripts/genai_registry.test.py` (CI) |
| **T-OT-019** | §11.2 wire format | GenAI-mode spans and metrics (kind, scope `schemaUrl`, monotonic sums, 20-bound histogram) encode byte-for-byte like the reference SDK protocol types | `scripts/test_otlp_protobuf.mjs` |
| **T-OT-020** | §6.7 backward compatibility | With `gen_ai_compat` (alone or with other values, including `gen_ai_v1`), a success and a failure agent job export every fact of a golden export captured before §6.7; in the default GenAI mode, every `gh-aw.*` and `github.*` attribute is kept | `send_otlp_span_legacy_contract.test.cjs` |
| **T-OT-021** | §10.3.1 model-routing observation attributes | For a valid collector/conclusion `routing.observation`, `gh-aw.conclusion.conclusion` contains `gh-aw.model_routing.observation.outcome` with value `success`, `failure`, or `skip`; `skip` also contains the permitted `gh-aw.model_routing.observation.skip_reason`, while `success` and `failure` do not. Missing, unreadable, malformed, untrusted, invalid, or non-conclusion evidence omits both attributes; no skip is synthesized and no metrics are added. Multiple collector/conclusion candidate records evaluate the last collector/conclusion event and fail closed if it is invalid. | Runtime OTLP contract tests covering provenance, malformed records, invalid verdicts, non-conclusion spans, absent files, and last-collector-event fail-closed behavior |
| **T-OT-022** | §10.3.2 model-selection provenance and adaptive routing attributes | On the agent job's `gh-aw.agent.conclusion` span, valid protected AWF and trusted prepare-output evidence emits only the applicable bounded attributes. `selection_source` is `router` or `fallback`; `fallback_reason` is present only for `fallback` and matches the identifier bound; adaptive routing values use only their declared vocabularies; `selection_differs` is boolean and appears only when comparison evidence is valid; `model_list_attempts` is a positive integer count and `model_list_result` is a bounded identifier when valid protected AWF proxy-log evidence exists. Missing, malformed, invalid, untrusted, unbound, or writable-path evidence omits the affected attributes. No other span, metric, metric dimension, log, or event receives these attributes. | `send_otlp_span` and model-attribution regression tests covering valid loaded and failure results, invalid values, protected-path enforcement, missing/untrusted evidence, run/attempt binding, conclusion-only emission, and absence from metrics and other spans |
| **T-OT-023** | §5.1 and §5.2 endpoint normalization | For main-workflow and imported object-form endpoints, an explicitly empty `metrics-url: ''` is serialized as `metrics_url:""`, while an omitted `metrics-url` remains absent. | Resolver and compiler regression tests for main and imported endpoints |
| **T-OT-024** | §6.1, §6.5, §8.1 gateway resource-attribute propagation | When OTLP is enabled, the generated MCP gateway invocation forwards inherited `OTEL_RESOURCE_ATTRIBUTES`, including configured stable attributes such as `service.namespace` and the workflow run identifier; an explicit `sandbox.mcp.env.OTEL_RESOURCE_ATTRIBUTES` value overrides inheritance; the generated invocation contains no duplicate forwarding entry and does not alter gateway `OTEL_SERVICE_NAME`. | `pkg/workflow/feature_observability_test.go` gateway propagation, opt-out, and explicit-override cases |


### 17.2 Optional Extension Tests

An implementation claiming Level 3 MUST add automated tests for every Level 3 feature it enables, including any OpenTelemetry-native root spans, full-duration job spans, metrics, structured logs, outcome span links, Collector mode, or versioned mirror companion files.

Level 3 extension tests MUST prove that the extension is additive. They MUST NOT require removal or renaming of Level 1 or Level 2 fields, files, environment variables, span names, or compatibility attributes.

### 17.3 Implementation Map

The following implementation areas are authoritative for the historical v0.4.0 compatibility baseline, which remains the baseline for this v0.11.0 specification and T-OT-011:

| Contract area | Implementation and tests |
|---|---|
| Frontmatter schema | `pkg/parser/schemas/main_workflow_schema.json`, `pkg/parser/schema_test.go` |
| Compiler normalization and env injection | `pkg/workflow/feature_observability.go`, `pkg/workflow/observability_otlp_test.go`, `pkg/workflow/safe_output_helpers_test.go` |
| Gateway credential scoping | `pkg/workflow/mcp_renderer.go`, `pkg/workflow/mcp_setup_generator.go`, `pkg/workflow/mcp_renderer_test.go` |
| MCP access-control fixture contract | `specs/github-mcp-access-control-compliance/README.md` |
| Replace-label fixture contract | `specs/replace-label-compliance/README.md` |
| Runtime setup/conclusion spans and JSONL mirror | `actions/setup/js/send_otlp_span.cjs`, `actions/setup/js/send_otlp_span.test.cjs`, `actions/setup/js/otel_contract.test.cjs` |
| Header and attribute masking | `actions/setup/sh/mask_otlp_headers.sh`, `actions/setup/sh/mask_otlp_attributes.sh`, `pkg/workflow/observability_otlp_mask_script_test.go` |
| Local validation target | `Makefile` target `validate-otel-contract` |

Any change that alters a listed compatibility surface MUST update the corresponding tests in the same change.

Outcome-evaluation span contracts SHOULD stay aligned with the governance and attribution
schema defined in `specs/intent-attribution-agent-governance.md`, especially when intent
context is added to outcome spans or links.

---

## 18. References

### 18.1 Normative References

- **[RFC 2119]** S. Bradner. *Key words for use in RFCs to Indicate Requirement Levels*. March 1997. https://www.ietf.org/rfc/rfc2119.txt
- **[W3C Trace Context Level 2]** W3C Distributed Tracing Working Group. *Trace Context Level 2*. https://www.w3.org/TR/trace-context-2/
- **[W3C Baggage]** W3C Distributed Tracing Working Group. *Baggage*. https://www.w3.org/TR/baggage/
- **[OpenTelemetry Specification]** OpenTelemetry Authors. https://opentelemetry.io/docs/specs/otel/
- **[OTLP]** OpenTelemetry Authors. *OpenTelemetry Protocol Specification*. https://opentelemetry.io/docs/specs/otlp/
- **[OpenTelemetry Semantic Conventions]** OpenTelemetry Authors. https://opentelemetry.io/docs/specs/semconv/
- **[Unified Agent Session Specification]** GitHub `gh-aw`. *Unified Agent Session Specification*, version 2.15.1, requirement T-UAS-094. https://github.com/github/gh-aw/blob/main/docs/src/content/docs/specs/unified-agent-session-specification.md
- **[CI/CD Spans]** OpenTelemetry Authors. *Semantic conventions for CI/CD spans*. https://opentelemetry.io/docs/specs/semconv/cicd/cicd-spans/
- **[CI/CD Metrics]** OpenTelemetry Authors. *Semantic conventions for CI/CD metrics*. https://opentelemetry.io/docs/specs/semconv/cicd/cicd-metrics/
- **[CI/CD Resources]** OpenTelemetry Authors. *CI/CD resource semantic conventions*. https://opentelemetry.io/docs/specs/semconv/resource/cicd/
- **[CI/CD Attributes]** OpenTelemetry Authors. *CI/CD attribute registry*. https://opentelemetry.io/docs/specs/semconv/registry/attributes/cicd/
- **[GenAI Spans]** OpenTelemetry GenAI SIG. *Semantic conventions for generative AI spans*. https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/gen-ai-spans.md
- **[GenAI Agent Spans]** OpenTelemetry GenAI SIG. *Semantic conventions for GenAI agent and framework spans*. https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/gen-ai-agent-spans.md
- **[GenAI Metrics]** OpenTelemetry GenAI SIG. *Semantic conventions for generative AI metrics*. https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/gen-ai-metrics.md
- **[GenAI Agent Metrics]** OpenTelemetry GenAI SIG. *Semantic conventions for GenAI metrics: agent metrics*.
  https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/gen-ai-metrics.md#generative-ai-agent-metrics
- **[GenAI Token Metrics]** OpenTelemetry GenAI SIG. *Semantic conventions for GenAI token metrics*.
  https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/gen-ai-token-metrics.md
- **[MCP Semantic Conventions]** OpenTelemetry GenAI SIG. *Semantic conventions for Model Context Protocol*. https://github.com/open-telemetry/semantic-conventions-genai/blob/main/docs/gen-ai/mcp.md

This version follows semantic-conventions-genai at commit `e6658f1` (2026-11-06),
which has no release tag, and semantic-conventions v1.45.0.

### 18.2 Informative References

- **[Collector Resiliency]** OpenTelemetry Authors. https://opentelemetry.io/docs/collector/resiliency/
- **[Collector Internal Telemetry]** OpenTelemetry Authors. https://opentelemetry.io/docs/collector/internal-telemetry/
- `docs/src/content/docs/reference/open-telemetry.mdx`
- `docs/src/content/docs/reference/frontmatter.md`
- `docs/src/content/docs/reference/mcp-gateway.md`
- `specs/safe-output-lifecycle.md`

---

## 19. Change Log

### Unreleased

- **Changed (Normative)**: Azure workload-identity exports refresh gh-aw-minted
  tokens within five minutes of expiry, with single-flight refresh, a 30-second
  failed-refresh cooldown, and at most one forced refresh/retry after HTTP 401
  (§5.9).
- **Preserved**: Refresh applies only to tokens whose hash matches the
  gh-aw-minted token; user-supplied `Authorization` headers, OIDC assertion
  isolation, validated HTTPS destinations, redirect restrictions, masking,
  unauthenticated-fallback prevention, and fail-open telemetry behavior remain
  required (§5.9, §15.1, §16.1).
- **Changed**: The `specs/otel/WorkloadIdentity.tla` model now permits the
  bounded Azure refresh instead of treating any repeated exchange as a
  violation, and adds refresh controls and witnesses (§5.9).

- **Corrected**: OTLP endpoint and header exclusion from AWF sandboxes depends on the effective AWF version supporting `--exclude-env` (v0.25.3+); older pins may inherit those variables. Copilot CLI direct export remains conditional on CLI telemetry and endpoint availability and is not guaranteed (§14.3).
- **Breaking**: GenAI mode is the default (§6.7). Built-in agent spans are `invoke_agent <gen_ai.agent.name>` (`INTERNAL`, sibling of the conclusion span), `gen_ai.usage.input_tokens` includes cache tokens, scope `schemaUrl` is set, and compatibility-only names and metrics are no longer emitted unless `OTEL_SEMCONV_STABILITY_OPT_IN` contains `gen_ai_compat`. `gen_ai_v1` and `gen_ai_latest_experimental` remain accepted; `gen_ai_latest_experimental` was previously ignored, so workflows that set only that value also change. Supersedes the version 0.8.0 default-change schedule, including its precondition that semantic-conventions-genai publish a release (§18.1 still pins a commit). §2.3 records this as the only exception to the additive rule, and sections now name GenAI mode and compatibility mode instead of "with/without the opt-in".
- **Changed**: Renamed routing-learning attributes to adaptive routing attributes and removed the redundant mode attribute and observe values (§10.3.2).
- **Added**: Model-selection provenance and bounded routing attributes on the agent job conclusion span (§10.3.2), with protected AWF evidence, fail-closed omission, and no metric or cross-span projection.
- **Added**: T-OT-022 conformance coverage for protected evidence, trusted prepare outputs, conclusion-only emission, invalid-value omission, and exclusion from metrics and other spans.
- **Added**: Additive model-routing observation attributes on `gh-aw.conclusion.conclusion` (§10.3.1), projected only from valid collector/conclusion `routing.observation` evidence defined by T-UAS-094; invalid or unavailable evidence fails closed without synthesizing `skip` or adding metrics.
- **Added**: Backend service correlation through W3C `traceparent`, header-safe job baggage using `cicd.pipeline.task.name`, and JSON `job_id` (§7.7.1), with endpoint coverage and trust-boundary requirements.
- **Added**: Additive, data-minimized `server.address` attribution for Copilot BYOK setup and conclusion spans (§10.3), with compiler propagation through `GH_AW_INFO_GENAI_ENDPOINT` and runtime normalization that excludes credentials, ports, paths, queries, fragments, invalid values, and unresolved expressions.
- **Clarified**: Outbound `traceparent` and `tracestate` forwarding to Copilot BYOK endpoints remains out of scope pending `github/gh-aw-firewall` support.

### Version 0.15.0 (Working Draft, December 23, 2026)

- **Added**: Optional `gh-aw.model_routing.model_list_attempts` and
  `gh-aw.model_routing.model_list_result` attributes on the agent job
  conclusion span (§10.3.2). The attributes are derived only from protected
  AWF proxy logs, use bounded validation, support model-list failure
  conclusions, and fail closed when evidence is missing or invalid.
- **Added**: T-OT-022 coverage for model-list attempt counts, result
  identifiers, invalid-value omission, and protected-evidence provenance.

### Version 0.13.1 (Working Draft, December 21, 2026)

- **Clarified**: MCP gateway OTLP setup inherits `OTEL_RESOURCE_ATTRIBUTES` from the trusted workflow runtime when OTLP is enabled, while an explicit `sandbox.mcp.env.OTEL_RESOURCE_ATTRIBUTES` value takes precedence; duplicate forwarding is prohibited (§6.1, §6.5, §8.1).
- **Added**: T-OT-024 coverage for inherited resource attributes, explicit gateway overrides, OTLP opt-out, duplicate suppression, and preservation of gateway `service.name` behavior (§17.1.2).

### Version 0.13.0 (Working Draft, December 21, 2026)

- **Changed (Normative)**: Compact unified session-log records MUST include the
  workflow trace ID when valid and MUST omit the span ID. Buffered events are
  correlated with the workflow trace rather than the conclusion setup span,
  because some events can predate that span (§12.5).

### Version 0.11.1 (Working Draft, December 14, 2026)

- **Clarified**: Explicitly empty `metrics-url` values MUST be preserved as
  `metrics_url:""` during normalization and serialization, while omitted
  values MUST remain omitted for both main-workflow and imported object-form
  endpoints (§5.1, §5.2).
- **Added**: T-OT-023 conformance coverage for explicit-empty versus omitted
  `metrics-url` serialization in main and imported endpoints (§17.1.2).

### Version 0.8.0 (Working Draft, November 22, 2026)

- **Added**: An explicit `observability.otlp: false` declaration (§5.1) that suppresses imported observability configuration, compiler-managed OTLP environment and credential injection, and §5.8 default fallback while preserving explicitly authored environment configuration and local telemetry mirrors.
- **Clarified**: Explicit upstream deprecation/removal labels and the §6.7.1 migration map for legacy agent spans,
  GenAI attributes and token metrics, including provider values, token-count semantics and mixed-mode queries.
- **Added**: the §6.7 opt-in; the §8.1 standard resource attributes; `gen_ai.provider.name`, `gen_ai.agent.name`,
  `gen_ai.usage.cache_write.input_tokens` and `error.type` on built-in spans; the `gen_ai.client.inference.usage.*`
  and `gen_ai.invoke_agent.duration` metrics.
- **Changed**: `gen_ai.system`, `gen_ai.usage.total_tokens`, `gen_ai.usage.cache_creation.input_tokens`,
  `gen_ai.workflow.name` and `gen_ai.client.token.usage` are compatibility names, still supported and on by default
  (not deprecated, §6.7); with the opt-in, the agent span
  is `invoke_agent` (`INTERNAL`) and `gen_ai.usage.input_tokens` includes cache tokens.
- **Added**: Opt-in built-in job metrics and the `logMetric()` API (§11.5, §12.6), including a separate local metrics mirror.
- **Added**: A normative requirement (§10.8) that completed BinEval records MUST produce `eval.result` events on `gh-aw.evals.conclusion`; when a not-evaluated status marker is present it takes precedence and answers are not emitted.
- **Added**: Non-normative follow-ups for PII redaction and exporter-failure test coverage, with tracked IDs T-OT-012 and T-OT-013.
- **Changed**: Copilot BYOK runs report the BYOK provider in `gen_ai.provider.name` (§10.3) instead of `github`.

### Version 0.6.0 (Working Draft, November 5, 2026)

- **Clarified**: Consolidated fail-closed endpoint, credential, mirror, fan-out, and shutdown safeguards in §16.6 and added a testable five-step finalization order in §16.5.
- **Added**: Cross-reference to the safe-output outcome evaluation contract, clarifying that the CLI emits JSON/JSONL and does not currently export outcome spans.

### Version 0.5.0 (Working Draft, August 27, 2026)

- **Added**: §5.8 Default Fallback — the compiler falls back to `${{ secrets.GH_AW_DEFAULT_OTLP_ENDPOINT || vars.GH_AW_DEFAULT_OTLP_ENDPOINT }}` / `${{ secrets.GH_AW_DEFAULT_OTLP_HEADERS }}` when no `observability.otlp` endpoint is configured in frontmatter or an import, forcing `if-missing: ignore` so an unset default is a silent no-op.
- **Added**: A normative requirement (§5.8, §6.4) that a default endpoint resolved with a URL but empty headers MUST be dropped by every span-emitting runtime path (job-setup, conclusion, outcome, MCP gateway), not only by whichever job performs credential validation, so no job ordering can allow unauthenticated export.
- **Added**: A normative requirement (§5.8) that the compiler MUST NOT emit a duplicate env-block mapping key when the workflow already defines an OTLP-related key (`OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME`, `OTEL_RESOURCE_ATTRIBUTES`, `OTEL_EXPORTER_OTLP_HEADERS`, `GH_AW_OTLP_ALL_HEADERS`, `GH_AW_OTLP_ENDPOINTS`, `GH_AW_OTLP_IF_MISSING`, `GH_AW_OTLP_ATTRIBUTES`).
- **Clarified**: §6.1 table entry for `GH_AW_OTLP_IF_MISSING` now cross-references the default fallback.

### Version 0.4.0 (Working Draft, June 18, 2026)

- **Corrected**: In default/current AWF-sandboxed runs with OTLP configured and effective AWF v0.25.3 or later, Copilot CLI spans are not exported to the configured OTLP backend because gh-aw excludes the OTLP export variables from the sandboxed agent, engine, and detection steps. Older AWF pins may inherit these variables, and unsandboxed runs are not subject to the exclusion; direct Copilot CLI export in those cases remains conditional, not guaranteed. The statement in the removal entry below that Copilot CLI spans are expected to export directly does not describe the supported default sandbox case.
- **Removed** (documentation correction, August 2026): References to a `copilot-otel.jsonl` local mirror/companion artifact. PR #32280 removed the file-export pipeline that produced it (`COPILOT_OTEL_FILE_EXPORTER_PATH` injection, artifact inclusion, and forwarding script); Copilot CLI spans are now expected to be exported directly to the configured OTLP backend and queried there.
- **Sync follow-up**: Keep the legacy local-mirror artifact name only as this historical note; repo-wide searches for that name SHOULD continue to return this changelog entry as the sole live reference after PR #32280.

- **Changed**: Reframed 0.4.0 as a non-breaking compatibility revision rather than a replacement telemetry standard.
- **Preserved**: `observability.otlp`, direct OTLP export, `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS`, `GITHUB_AW_OTEL_TRACE_ID`, `GITHUB_AW_OTEL_PARENT_SPAN_ID`, `TRACEPARENT` compatibility, built-in setup/conclusion spans, `gen_ai.system`, `gen_ai.usage.total_tokens`, and raw OTLP JSONL mirror behavior.
- **Clarified**: Standard OpenTelemetry attributes such as `gen_ai.provider.name` and CI/CD attributes may be emitted as additive aliases, not replacements for existing fields.
- **Clarified**: Pipeline root spans, full-duration job spans, Collector mode, metrics, structured logs, and outcome links are future or Level 3 extensions unless already implemented.
- **Clarified**: A versioned mirror envelope may be added only as an additive format; `/tmp/gh-aw/otel.jsonl` remains raw OTLP/JSON lines for compatibility.
- **Added**: Metric cardinality, privacy, redaction, and secret-handling guidance while preserving existing artifacts and query surfaces.
- **Added**: Inlined compatibility validation requirements, optional extension tests, and the implementation map so this document is self-contained.
- **Added**: Consolidated fail-closed safeguards for export, endpoint fan-out, and shutdown handling.
- **See also**: `specs/safe-output-lifecycle.md` (Change Log, Version 1.0.1) for aligned outcome-taxonomy and provenance rules.

### Version 0.3.0 (Working Draft, June 15, 2026)

- Consolidated OTLP behavior and `cicd.automation.*` conventions into one repository specification.
- Added MCP gateway and API proxy spans.
- Added initial trace, attribute, resource, propagation, outcome, and conformance sections.

### Version 0.2.0 (Working Draft)

- Added the initial trace model, span attributes, outcome spans, resource attributes, and trace-ID propagation.

### Version 0.1.0 (Working Draft)

- Defined the initial `observability.otlp` compiler and runtime contract.

---

## License

Copyright (c) 2026 GitHub, Inc.
This specification is provided under the MIT License.
