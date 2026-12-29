---
title: Automatic Model Selection Specification
spec: true
description: Formal specification for routed and non-routed automatic model selection across main agents, threat detection, and sub-agents in GitHub Agentic Workflows
sidebar:
  order: 1360
---

# Automatic Model Selection Specification

**Version**: 1.13.0\
**Status**: Draft\
**Publication Date**: 2026-12-28\
**Editor**: GitHub Agentic Workflows Team\
**This Version**: [automatic-model-selection-specification](/gh-aw/specs/automatic-model-selection-specification/)\
**Latest Published Version**: This document

---

## Abstract

This specification defines automatic model selection in GitHub Agentic Workflows (`gh-aw`), covering both routed selection (`model: router`, `router/*`, `engine.model-routing`, and implicit default routing) and non-routed tier-fallback selection (`POST /select-model`) across main agents, threat detection, and sub-agents. Engine definitions declare the static capabilities shared by the compiler and setup action. Engine-specific rules apply where runtime harnesses differ.

Model identifier grammar, URL-style parameter encoding, alias map format, merge precedence, and explicit alias resolution remain in the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/). Unified session projection of `model.resolution`, `model.config`, and `firewall.model_routing` events is defined in the [Unified Agent Session Specification](/gh-aw/specs/unified-agent-session-specification/).

## Status of This Document

This is a **GitHub Agentic Workflows project specification**, written using W3C-inspired document conventions. It is **not an official W3C standard**, W3C publication, or W3C-endorsed recommendation.

Version 1.0.0 splits automatic model selection out of the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/) (versions 1.9.0 through 1.16.0) into a standalone contract. It may be updated, replaced, or made obsolete at any time under the project's review process.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Built-In Engine Capability Table](#4-built-in-engine-capability-table)
5. [Triggering and Precedence](#5-triggering-and-precedence)
6. [Routed Selection](#6-routed-selection)
7. [Non-Routed Selector Protocol](#7-non-routed-selector-protocol)
8. [Role Rules](#8-role-rules)
9. [Engine-Specific Notes](#9-engine-specific-notes)
10. [Compliance Testing](#10-compliance-testing)
11. [Sync Notes](#11-sync-notes)
12. [References](#12-references)
13. [Change Log](#13-change-log)

---

## 1. Introduction

### 1.1 Purpose

When a workflow omits a concrete model or selects `router` or `auto`, `gh-aw` and the Agent Workflow Firewall (AWF) choose a concrete model, wire API endpoint, and reasoning effort that the configured engine can actually drive. Separating automatic selection from the alias syntax specification keeps identifier and alias-map rules stable while giving compiler routing configuration, AWF `POST /select-model` selection, and engine capability constraints one normative home.

### 1.2 Scope

This specification covers:

- Static engine capabilities declared in frontmatter and workflow/runtime narrowing rules
- Precedence between concrete pins, authored `models[""]`, shadowed `models.auto`, routed selection, and non-routed `POST /select-model` selection
- Routed main-agent selection (`router`, `router/*`, implicit routing, `model-routing: false`, `model-routing.allowed-models`, AWF version gates, and compiled `apiProxy.routing` constraints)
- Top-level `model-routing.adaptive` configuration, precedence, eligibility, compatibility behavior, and isolated routing history
- Non-routed automatic selection through AWF `POST /select-model`, including request constraints, response validation, failure causes, and `agent/model-resolution.json` provenance
- Role-specific rules for the main agent, threat detection, and sub-agents
- Engine-specific runtime notes for Copilot (CLI and SDK), Claude, Codex, Pi, Goose, and OpenCode
- Conformance tests (`T-MAF-060` through `T-MAF-097`, preserving migrated IDs)

This specification does NOT cover:

- Model identifier grammar, query-parameter syntax, alias map YAML, three-layer merge precedence, or explicit alias/glob resolution (see [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/))
- AWF internal router classification, coding-tier tables, or `/reflect` admission logic (see AWF configuration specification)
- `usage/aw_session.jsonl` serialization or collector projection schemas (see [Unified Agent Session Specification](/gh-aw/specs/unified-agent-session-specification/))

---

## 2. Conformance

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

A conforming `gh-aw` implementation MUST satisfy all normative requirements in Sections 4 through 9 for the built-in engines and roles it supports, and MUST emit the failure causes and provenance records specified in Sections 7 through 9.

---

## 3. Terminology

**Automatic Selection**: Choosing a concrete model, wire endpoint, and reasoning effort without naming a specific model ID or explicit non-`auto` alias. Includes both routed selection and non-routed tier-fallback selection.

**Routed Selection**: Per-run main-agent selection driven by AWF's model router (`model: router`, `router/economy`, `router/balanced`, `router/robust`, deprecated `engine.model-routing`, or implicit default routing), with deterministic tier fallback on AWF v0.29.21+.

**Adaptive Routing**: Routed main-agent selection with `model-routing.adaptive: true`, where eligible routed runs record selection outcomes and costs and subsequent routing MAY use that history. Adaptive routing augments ordinary routing without replacing it.

**Routing History**: Per-workflow, repository-scoped records used by adaptive routing. Routing history is isolated from the agent workspace and stored on the reserved `memory/adaptive-routing/<workflow-id>` branch.

**Non-Routed Tier-Fallback Selection**: Read-only selection via AWF's `POST /select-model` endpoint (AWF v0.29.22+) that applies the same admission, endpoint, and effort constraints as router fallback without invoking the router classifier.

**Engine Capability Table**: The JSON generated from bundled and repository-maintained engine definitions and packaged with both the compiler and the setup action.

**Selector Effort Vocabulary**: The seven AWF reasoning effort values (`none`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`), distinct from the compile-time alias `?effort=` validation values (`low`, `medium`, `high`) defined in the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/#61-effort).

**Authored Default Policy (`models[""]`)**: An empty-string alias entry declared in the main workflow frontmatter or an imported workflow.

**Shadowed `auto`**: At compile time, any authored `models.auto` declaration suppresses the `auto`-to-`router` rewrite. At runtime, `auto` is shadowed when the effective `models.auto` alias list differs from the built-in `["copilot/auto", "large"]` definition (the compiler omits unchanged built-in entries), routing `auto` through explicit alias resolution instead of `POST /select-model`.

**Compatibility Path**: Pre-selector behavior preserved for non-routed selection when AWF is disabled, the catalogue is disabled, the AWF or `apiProxy` pin lacks `POST /select-model`, `/reflect` omits `model_selector`, a pre-AW-2a Pi lock is used, or `POST /select-model` returns `unsupported_provider`.

---

## 4. Built-In Engine Capability Table

Static per-engine automatic-selection capabilities MUST be maintained in `engine.options.model-selection` in the YAML frontmatter of the engine's bundled definition (`pkg/workflow/data/engines/`) or repository-maintained shared definition (`.github/workflows/shared/`). The existing `engine.options` map keeps imports compatible with older compilers. `make sync-model-routing-engines` reads the definitions listed in `scripts/generate_model_routing_engines/`, generates `pkg/workflow/data/model_routing_engines.json`, and copies it byte-identically to `actions/setup/js/model_routing_engines.json`. Do not edit the generated copies. Release packaging checks that both copies match the definitions before it builds the release binaries.

The compiler and runtime harnesses MUST use the packaged capabilities keyed by engine ID. Workflow frontmatter cannot override those capabilities, and existing locks and imports do not need the metadata to keep their previous behavior.

### 4.1 Top-Level Vocabularies

- `reasoning_efforts`: `["none", "minimal", "low", "medium", "high", "xhigh", "max"]`
- `endpoints`: `["/v1/messages", "/responses", "/chat/completions"]`

### 4.2 Per-Engine Frontmatter

The generator rejects unknown or duplicate values in `endpoints` and `supported-efforts`, and requires canonical effort names as keys in `effort-min-versions` and `effort-map`. Each `engine.options.model-selection` block declares:

- `endpoints`: Ordered wire API paths the engine can drive.
- `allow-endpoint-override`: Whether a **routed** runtime harness may reconcile AWF's reported endpoint with a verified engine-compatible endpoint advertised in `/reflect` `routing_models` when `candidate_metadata_complete: true` and Section 6.2 permits reconciliation. For Claude and Codex, a nonempty `apiProxy.routing.endpoints` list in the runtime AWF configuration disables reconciliation. This flag does not relax non-routed `POST /select-model` validation, which always requires the returned endpoint to be in the requested `endpoints`.
- `candidate-models` (optional): Model-family glob patterns restricting eligible models.
- `supported-efforts`: Subset of `reasoning_efforts` accepted by the engine, an empty list (`[]`) when only models verified to allow omitted effort are eligible, or `null` (as in Goose) for effort-unaware, model-only selection on AWF v0.29.23+ (omitting reasoning effort).
- `effort-min-versions` (optional): Map of effort name to minimum engine version required to accept that effort.
- `effort-map` (optional): Map of canonical selector effort names to engine-native spellings.
- `selector-providers` (optional): Providers for which the engine may use the non-routed selector. Selection MUST be restricted to the listed providers for declarative engines using this opt-in.

The generated JSON uses underscores for multiword field names. Engines opting into automatic selection SHOULD declare static capabilities in their definitions rather than introducing parallel engine switches.

### 4.3 Workflow and Runtime Narrowing

Inputs that depend on workflow configuration or launch state stay in code and MUST narrow (never widen beyond what the engine supports) the defaults from `model_routing_engines.json`:

- **Copilot**: Copilot SDK on native `anthropic` narrows `endpoints` to `["/v1/messages"]`. A configured Copilot CLI wire API narrows `endpoints` to its single path (`messages` -> `/v1/messages`, `responses` -> `/responses`, `completions` -> `/chat/completions`).
- **Pi**: A static `engine.config.model.api` narrows `endpoints` to its matching path (`anthropic-messages` -> `/v1/messages`, `openai-responses` -> `/responses`, `openai-completions` -> `/chat/completions`). When a workflow pins a Pi version below `effort-min-versions.max` (`1.3.0`) or uses an expression-valued version, `max` MUST be excluded from `supported_efforts`. Canonical `none` maps to `off` when applying to Pi, and `off` maps back to `none` in selector requests.
- **Claude and Codex**: Static table entries apply directly unless narrowed by a sub-agent or session effort rule in Section 9.

An authored `engine.child-sessions: true` opt-in MUST be accepted only when the resolved engine advertises the `child-sessions` capability. The compiler MUST reject the workflow otherwise. When accepted, `GH_AW_CHILD_SESSIONS=1` MUST be exposed only to the main agent launch and MUST NOT be exposed to detection, bundled-agent discovery, or child-session launches.

---

## 5. Triggering and Precedence

### 5.1 Precedence Rules

Precedence is evaluated per role against that role's effective model (for example, a pinned main model does not suppress an explicit `auto` sub-agent):

1. **Authored default policy (`models[""]`)**: An authored `models: { "": [...] }` entry in the main workflow frontmatter or an imported workflow counts as an explicit model choice for omitted models. It MUST suppress implicit default routing in every phase (including threat detection) and MUST bypass omitted-model `POST /select-model` selection. It does NOT shadow an explicit `auto` for any role.
2. **Shadowed `models.auto`**: Any authored `models.auto` declaration suppresses the compile-time `auto`-to-`router` rewrite. At runtime, an effective `models.auto` list that differs from the built-in `["copilot/auto", "large"]` definition shadows built-in `auto` and routes `auto` through explicit alias resolution ([Model Alias Format Specification](/gh-aw/specs/model-alias-specification/#8-fallback-resolution-algorithm)) with zero `POST /select-model` calls. On a modern non-routed Claude main launch, a qualified shadowed `auto` resolves against the configured endpoint; the selector prefix does not change providers. Restating the identical built-in `models.auto` list does not shadow runtime selection because unchanged built-in entries are omitted from the runtime alias overlay.
3. **Compile-time `auto` normalization to routing**: On a main-agent workflow eligible for routing on AWF and `apiProxy` v0.29.21+ without an authored `models.auto` or existing routing config, bare `auto` or `copilot/auto` normalizes at compile time to explicit-style routing (`model: router`, preserving GitHub Copilot inference for `copilot/auto` on Claude and Codex when no explicit `engine.model-provider` is set). Workflows that fail routing eligibility or validation roll back to their non-routed `auto` behavior and are evaluated under rules 4 and 5 below.
4. **Concrete pins and runtime overrides**: For the role they target, concrete model IDs, non-routed aliases other than `auto`, and concrete runtime overrides (`GH_AW_MODEL_AGENT_*`, `GH_AW_DEFAULT_MODEL_*`, `COPILOT_PROVIDER_WIRE_MODEL`, concrete CLI `-m` / `--model` / `-c model=` flags, or a top-level Codex `config.toml` `model`) bypass automatic selection. A runtime model override may take precedence over implicit default routing, but MUST NOT bypass an explicit `model: router`.
5. **Unshadowed automatic inputs**: When none of the applicable bypasses in rules 1 through 4 applies to that role's effective model, automatic selection is triggered by:
   - An explicit router value (`router`, `router/economy`, `router/balanced`, `router/robust`) on the main agent or a supported sub-agent, or implicit default routing on the main agent (Sections 6 and 8.3);
   - An eligible, bare, unshadowed size alias on a main agent or inline sub-agent (Section 6);
   - An omitted main model (without `models[""]`) on a non-routed built-in engine (Section 8.1); or
   - An unshadowed `auto` spelling (`auto`, `copilot/auto`, `github-copilot/auto`, `github/auto`, or `<engineProvider>/auto` for native `openai` or `anthropic`, with optional `?effort=...`) for main agent, threat detection, or supported sub-agents (Sections 7 through 9).

### 5.2 Non-Routed Selector Compatibility Gate

On a non-routed Claude main launch compiled for selector-capable AWF with the model catalogue enabled, an omitted model MUST resolve an authored `models[""]` without calling `POST /select-model`. An actual override, such as a concrete `--model`, still wins. For example, with `engine.model-provider: github`, `models: { "": [copilot/claude-haiku-4.5] }` launches Claude with `claude-haiku-4.5` if no model is configured. The authored alias uses the shared catalogue resolution and refresh behavior, not selector discovery. If the compiler deferred the default to the harness but the runtime cannot resolve it, the harness MUST report the failure instead of launching Claude with an implicit model. This does not change the detector or eval defaults.

Non-routed `POST /select-model` selection applies only when all required runtime capabilities are present. Implementations MUST keep the engine's compatibility path when any of the following holds:

- AWF sandboxing is disabled (`sandbox.agent: false` or `AWF_REFLECT_ENABLED` is not `1`);
- `engine.model-catalog: false` is set (zero selector calls; configured model passes through verbatim);
- The workflow pins an AWF or `apiProxy` release older than `v0.29.22`, or uses a pre-AW-2a Pi lock;
- A successful `/reflect` response omits `model_selector`; or
- `POST /select-model` returns `unsupported_provider`.

For a non-routed, sandboxed native Anthropic Claude main launch in the `agent` phase, when `AWF_REFLECT_ENABLED` is `1`, the model catalogue is enabled, no effective `ANTHROPIC_MODEL` or `GH_AW_MODEL_FALLBACK` is configured, and no authored `models[""]` alias is present, a failed initial `/reflect` read MUST be followed by exactly one refresh before the selector gate is evaluated. If the refreshed read succeeds and provides `model_selector`, the harness MUST permit `POST /select-model`. If both `/reflect` reads fail, the harness MUST continue through Claude's compatibility behavior and emit a diagnostic. A successful `/reflect` response without `model_selector` MUST NOT trigger a refresh. `POST /select-model` MUST NOT be retried. Routing, detection, configured models, authored defaults, disabled catalogues, and other providers are outside this refresh behavior.

The refresh's `/reflect` request MUST time out after at most three seconds. The harness MUST reuse a recovered catalogue for the rest of startup, including sub-agent initialization.

Outside the applicable selector path, `auto` retains each engine's compatibility behavior: a Copilot gateway sentinel on Pi and Codex, Claude's own selection on Claude, or the newest advertised Claude Sonnet, Opus, or Haiku model when Claude uses the Copilot provider while skipping models marked `automatic_selection_eligible: false` ([Model Alias Format Specification §8.4.4](/gh-aw/specs/model-alias-specification/#844-automatic-selection-eligibility)).

On modern non-routed Claude and Codex main launches with the selector capability, an effective `auto` shadowed by `models.auto` MUST launch with the resolved alias rather than the legacy sentinel or an engine-chosen default. For example, `model: auto` with `models: { auto: [copilot/claude-haiku-4.5] }` launches Claude on `claude-haiku-4.5` with zero selector calls. The same rule applies to Codex with a compatible alias target, including when its effective `auto` comes from a runtime model override. An explicit provider override scopes the alias lookup to the catalogue for the endpoint that will be used.

Routed eligibility and routed AWF version gates are separate from this non-routed gate and are defined in Section 6.

---

## 6. Routed Selection

On supported built-in launchers with AWF and `apiProxy` v0.29.25+, direct `small`, `medium`, and `large` choices map to `economy`, `balanced`, and `robust`. The compiler MUST retain alias resolution on opt-out, shadowing, parameters, configured fallback chains or failed sidecar eligibility. Main agents MUST pass explicit routing validation before normalization and then follow the same startup gates. This does not apply to threat detection, evals or enclaves.

Only compiler-admitted size roles that fit the final staged payload may send `role` and the corresponding `objective` to `POST /select-model`. A supported launcher and provider MUST keep using this path when `model_selector.router_backed` is true even during a router outage, allowing tier fallback. Older proxies and unstaged size roles MUST use alias resolution even when another role enables routing.

Routed selection applies to the main agent and to sub-agents that meet the requirements in Section 8.3. Threat detection, evals, and other jobs MUST reject reserved router values. Implementations MUST NOT forward these values as literal model identifiers ([Model Alias Format Specification §9.4](/gh-aw/specs/model-alias-specification/#94-reserved-router-values)).

### 6.1 Router Selectors, Eligibility, and Opt-Out

- **Explicit router values**: `router` (`mode: auto`), `router/economy`, `router/balanced`, and `router/robust` all normalize to `engine.model-routing` with `goal: cost` and MUST NOT be passed to the engine as literal model identifiers. Explicit `model: router` requires AWF sandboxing and `engine.model-catalog` enabled; disabling AWF or setting `engine.model-catalog: false` fails compilation rather than silently falling back to a compatibility path. For built-in routing engines, explicit and expression-driven routing remain valid on routing-capable AWF pins older than v0.29.21 (such as v0.29.20), omitting only the newer fields gated in Section 6.2.
- **Declarative routing**: Aider, Crush, DeepSeek Harness, and OpenCode MUST use an explicit router value, a definition with `behaviors.capabilities.task-model-routing: true` and a compatible harness, the default GitHub Copilot inference target, and AWF and `apiProxy` v0.29.22 or newer. The compiler MUST reject an explicit route that cannot meet those requirements. These engines do not opt into implicit routing, `auto` normalization, expression-driven routing, or the deprecated nested routing syntax. Fixed and non-routed automatic models are unchanged.
- **Authored `auto` normalization**: As in Section 5.1 rule 3, eligible main-agent workflows authoring `auto` or `copilot/auto` normalize to `model: router` when both AWF and `apiProxy` are v0.29.21+; ineligible workflows roll back to non-routed behavior.
- **Implicit default routing**: Eligible workflows using GitHub Copilot inference route automatically when both AWF and `apiProxy` are v0.29.21+ and no model and no `models[""]` entry are set. With `engine.model-catalog: false`, or when either AWF or `apiProxy` is older than v0.29.21 (lacking router fallback), implicit routing is not applied and the workflow keeps its non-routed default.
- **Top-level opt-out**: `model-routing: false` (in the workflow or a shared import) MUST disable implicit routing without selecting a model or changing model override precedence. It MUST NOT be combined with a literal router selector or a shortlist. `true` is not a valid selector.
- **Shortlist**: A literal router value MAY be combined with one top-level `model-routing.allowed-models` shortlist in the workflow or a shared import. It MUST narrow only the main agent's router candidates, matching the nested shortlist behavior. It MUST NOT enable implicit routing, restrict sub-agents, override `models.allowed` or `models.blocked`, or be silently ignored when the effective model is fixed or expression-valued. The top-level `model-routing:` block does not accept `goal` or `mode`.
- **Deprecated nested syntax and removed `cost-speed`**: Compilers SHOULD warn on authored `engine.model-routing` declarations (including imports). Compilers MUST reject `goal: cost-speed` across all AWF versions (in both main workflows and shared imports) with migration guidance directing authors to choose a cost level explicitly, and MUST NOT substitute `cost` or advertise an equivalent router selector.
- **Runtime expression resolution**: A main-agent model that is a single expression reading only contexts the activation job resolves identically to later jobs, on a workflow eligible for routing, MAY resolve to a router value at run time. The activation job MUST resolve it once, route the run at that level, and pass the resolved value to later jobs; any other reserved identifier, variable, or ineligible workflow resolving to a router value MUST stop the run before the agent starts.
- **Adaptive-routing setting and precedence**: `model-routing.adaptive` MUST be a boolean when present. The workflow's own value takes precedence over the first imported value that defines it; otherwise the repository default under `model_routing.adaptive` applies. When no value is supplied, adaptive routing is disabled. A value of `false` MUST disable adaptive recording and history-based adaptation while preserving ordinary model routing and MUST NOT delete existing routing history.
- **Adaptive-routing behavior**: When enabled, adaptive routing MUST apply only to a workflow whose main agent is selected by AWF model routing on a supported Copilot, Claude, Codex, or Pi engine. Eligible routed runs MUST record the routed model, effort, outcome, and applicable cost evidence, and subsequent eligible routing MAY use the recorded history to retain, test, or change model choices. Adaptive routing MUST NOT itself enable model routing, require a shortlist, or alter the ordinary routing selector vocabulary.
- **Eligibility and failure behavior**: Adaptive routing requires AWF `v0.29.24` or newer and a compatible `apiProxy` image. An explicit `model-routing.adaptive: true` MUST fail compilation when the workflow is not eligible, including when it is not routed, uses an unsupported engine, is a work-queue worker, reusable workflow, experiment workflow, lacks the conclusion job required to publish the unified session, cannot derive a valid routing-history branch, or lacks required read permissions. A repository default MUST skip an ineligible workflow without changing its ordinary routing or component pins.
- **Run and trust boundaries**: Adaptive history MUST be recorded only for eligible first-attempt runs whose workflow definition is trusted according to the implementation's default-branch or trusted pull-request conditions. Fork, bot, non-default-base, rerun, review-triggered, and otherwise untrusted runs MUST continue with ordinary routing and MUST NOT write adaptive history.
- **History isolation and branch reservation**: Routing history MUST be isolated per repository and workflow. The history branch MUST be named `memory/adaptive-routing/<workflow-id>`, subject to workflow-ID validation, and MUST be reserved for adaptive-routing history. Repository-memory facilities and the agent MUST NOT write that branch or otherwise expose it as agent-editable workflow state.
- **Compatibility rejection**: Implementations MUST reject the obsolete `model-routing.learning` configuration, including the former `learning: observe` vocabulary, rather than silently interpreting it. Migration diagnostics MUST direct authors to `adaptive: true` or `adaptive: false`. The repository default form under `model_routing.learning` MUST likewise be rejected.

### 6.2 Compiled Constraints, Native Providers, and Fallback

- **Endpoints (`apiProxy.routing.endpoints`)**: On AWF and `apiProxy` v0.29.21+, the compiler MUST emit `apiProxy.routing.endpoints` from Section 4 (with workflow narrowing) so AWF excludes incompatible models before router ranking or fallback. Older AWF or `apiProxy` pins MUST omit this field for strict config-schema compatibility.
- **Claude and Codex endpoint binding**: For a selected `/reflect` result, the runtime MUST load the AWF configuration before routed Claude or Codex startup. When `apiProxy.routing.endpoints` is a nonempty list, endpoint override reconciliation MUST be disabled, and any AWF-selected endpoint not in the configured list MUST be rejected before launch. Claude MUST remain bound to the Messages endpoint (`/v1/messages`), and Codex MUST remain bound to the Responses endpoint (`/responses`). A selection conflicting with the configured constraints or the engine's fixed wire API MUST stop launch, even when the model also advertises an engine-compatible endpoint. A configuration with no endpoint constraints retains legacy reconciliation. If the runtime AWF configuration is missing, the harness MUST preserve legacy reconciliation and emit a warning. A malformed or unreadable runtime AWF configuration MUST reject the selected launch without masking a routing failure already reported by AWF.
- **Supported efforts (`apiProxy.routing.supportedEfforts`)**: On AWF and `apiProxy` v0.29.22+, the compiler MUST emit `apiProxy.routing.supportedEfforts` from Section 4 (applying `effort_min_versions`). Naturally effort-free models remain eligible. Older pins MUST omit this field.
- **Native providers**: Copilot and Pi route on GitHub Copilot; Claude and Codex route on GitHub Copilot with `model-provider: github`, or on native `anthropic` (Claude) and `openai` (Codex) when given an explicit router value or an eligible bare size alias. Native routing uses the configured provider (`apiProxy.routing.provider`) and MUST NOT switch accounts or providers.
- **Router fallback**: When both AWF and `apiProxy` are v0.29.21+, if no eligible model is in AWF's router tables or the router cannot choose, AWF falls back deterministically to the highest-tier eligible model and records `selection_source: "fallback"` with the triggering `fallback_reason` (for example `router_unavailable` when the router cannot respond, or `no_route` when no eligible model is in the router tables or no more specific reason applies). AWF fallback fails only when no compatible model exists.
- **Declarative binding**: The compiler MUST emit each engine's table constraints for both ranking and fallback. Aider, Crush, and OpenCode bind `/chat/completions`; DeepSeek Harness binds `/v1/messages`, `/responses`, or `/chat/completions` and does not support explicit `none` effort. The launcher MUST apply the Copilot wire model, endpoint, and selected effort (or preserve its omission) from `/reflect`. It MUST reject a missing or incompatible selection before spawning the engine, without rewriting the endpoint or calling `/select-model`. The applied tuple and AWF selection provenance are recorded in `usage/aw_session.jsonl`.
- **OpenCode effort omission**: When `/reflect` supplies no effort, the outbound Chat Completions request MUST omit `reasoning_effort`. The launcher may set the internal `reasoningEffort` setting to `null` to clear a repository default; that setting is not the outbound request field.

### 6.3 No-routing baseline

Before launching a routed main agent, the harness determines the model that
would have run **without** routing. It resolves a concrete pin or non-router
alias (including an authored size alias) against the provider's live catalogue.
For a router value or implicit routing, a concrete runtime override takes
precedence over the authored `models[""]` default.

With neither override nor default, only the built-in engines eligible for
omitted-model selection in Section 8.1 use `POST /select-model` while AWF is
live. Copilot and Pi use GitHub Copilot; Claude and Codex use their configured
GitHub Copilot or native Anthropic and OpenAI provider, respectively. The query
retains the non-routed endpoint, model policy and effort constraints. It sends
no routing objective, sub-agent role or router shortlist. Only a tier-fallback
answer is usable. The query MUST NOT change the launch or emit `model.resolution`.

The runner publishes the concrete result as `model.config.baselineModel`
(T-UAS-080). Declarative passthrough, missing selector support for automatic
defaults, and unavailable or unresolved catalogue results leave the baseline
unknown without failing the routed launch.

When `/reflect` advertises `baseline_pricing: true`, the harness registers the
verified provider and concrete model once with `POST /baseline-pricing` on the
same AWF management origin before inference. This includes pins and aliases
that need no selector call. The optional registration does not change the
selected model, generate a resolution event or initiate inference. Failure or
older AWF versions leave model identity intact and must not block launch.

---

## 7. Non-Routed Selector Protocol

Non-routed automatic selection uses AWF's read-only `POST /select-model` endpoint through one shared runtime helper (`selectModelFromAWF`, wrapped by `selectSubagentModelFromAWF` for sub-agents, in `actions/setup/js/awf_model_routing.cjs`).

### 7.1 Request Contract

When the compatibility gate in Section 5.2 is satisfied, the selector helper builds constraints from Section 4 (`getAWFSelectorConstraints`) and sends a JSON `POST` request to `/select-model` on the `/reflect` management origin. The advertised URL must resolve to that HTTP(S) endpoint without credentials, query, or fragment. The request does not follow redirects:

| Field | Required | Semantics |
|---|---|---|
| `provider` | Yes | Canonical target provider (`copilot`, `anthropic`, `openai`, etc.) |
| `endpoints` | Yes | Non-empty list of allowed wire API paths from Section 4 (narrowed) |
| `supported_efforts` | Yes | Allowed effort values from the selector vocabulary (`[]` when only verified effort omission is allowed, or `null` for model-only selection on AWF v0.29.23+) |
| `candidate_models` | Optional | Glob patterns restricting eligible model IDs (for example `["claude-*"]`) |
| `allow_no_effort` | Optional | Sent as `false` when an omitted (`null`) effort is disallowed; defaults to `true` when omitted |
| `effort_override` | Optional | Canonical selector effort requested explicitly (engine spellings such as Pi `off` are mapped back before sending; `?effort=auto` requests no override) |
| `objective` | Optional | Selection objective (`auto`, `economy`, `balanced`, `robust`) when routing-backed selection is requested |
| `role` | Optional | Sub-agent role name for cached startup classification lookup and proxy-side `subagent_selection` audit logging (AWF v0.29.25+ when `model_selector.router_backed: true`) |

For non-routed `auto` selection without `objective`, `role` is omitted from the AWF request body for compatibility with pre-v0.29.25 proxies. For explicit router values (`router`, `router/economy`, `router/balanced`, `router/robust`) and router-backed `auto` selection on sub-agents when `model_selector.router_backed: true`, `objective` MUST be sent alongside `role` whenever the role name satisfies the AWF sub-agent role grammar (1 to 128 characters, not `main`, matching `[A-Za-z0-9][A-Za-z0-9_.:/-]*`).

### 7.2 Answer Validation and Failure Handling

Before returning a `selected` answer to any caller, the shared selector helper MUST validate every field against the canonical vocabularies (Section 4.1) and the request constraints:

1. `wire_model` is a valid wire model ID: 1 to 128 characters matching `[A-Za-z0-9._/:@-]`.
2. `endpoint` is a canonical endpoint from Section 4.1.
3. `provider` matches the requested provider.
4. `endpoint` is a member of the requested `endpoints`.
5. `wire_model` matches at least one requested `candidate_models` pattern when `candidate_models` was sent.
6. If `effort` is present and non-null, it is a non-empty string in the canonical selector effort vocabulary (Section 4.1).
7. `effort` matches `effort_override` when `effort_override` was set.
8. `effort` is non-null when `allow_no_effort` is `false`.
9. When `effort` is non-null, it is a member of `supported_efforts` and maps cleanly through any engine `effort_map`.

When present, the selector's `selection_source` is `"router"` or `"tier_fallback"`. AWF's `"fallback"` value describes run-level router fallback (Section 6), not a `POST /select-model` response or a protected sub-agent selection.

Failure handling MUST follow these rules:

- **`unsupported_provider`**: Return a compatibility signal; the harness MUST fall back to its compatibility path (Section 5.2).
- **Terminal failures**: `no_eligible_candidate`, `catalog_unavailable`, HTTP or transport errors, and out-of-constraint selector answers are terminal. The harness MUST fail before launch and MUST NOT fall back to wildcard alias guessing.
- **Consistent failure causes**: Any rejected or failed selector call MUST produce a `failed` `model.resolution` record (except when suppressed for detection or repository agents as noted in Sections 8 and 9) carrying `selection_source` (`"router"` when rejecting a router-backed selection, otherwise `"tier_fallback"`) and cause:
  - `catalog_unavailable`: HTTP/network errors, malformed payloads, invalid wire model IDs, missing or mismatched providers, or non-canonical endpoint/effort values outside Section 4.1;
  - `unsupported_endpoint`: a canonical endpoint outside the requested `endpoints`;
  - `no_eligible_candidate`: AWF `no_eligible_candidate`, or canonical model/effort values violating `candidate_models`, `effort_override`, `allow_no_effort: false`, or `supported_efforts`.

### 7.3 Unified Session Provenance

Agent-phase selector outcomes are written to `agent/model-resolution.json` and projected into `usage/aw_session.jsonl` as `model.resolution` events ([Unified Agent Session Specification, T-UAS-074](/gh-aw/specs/unified-agent-session-specification/#4-core-event-vocabulary-normative)).

- Successful records carry `engine`, `role`, `configured_model` (empty `""` for omitted main-agent defaults), `resolved_model`, `provider`, `status: "resolved"`, `effort` (canonical selector value or `null`), `tier`, and `selection_source` (`"router"` or `"tier_fallback"`).
- Failed records carry `resolved_model: null`, `status: "failed"`, the normalized `cause`, `selection_source` (`"router"` or `"tier_fallback"`), and omit or null `effort` and `tier`.
- Sub-agent harnesses MUST defer publishing the `resolved` record until applying or staging the child definition succeeds.

---

## 8. Role Rules

### 8.1 Main Agent

For non-routed native main-agent launches (`copilot`, `claude`, `codex`, `pi`) meeting the Section 5.2 gate, an omitted model (without `models[""]` or a concrete override pin) or an unshadowed `auto` selector MUST invoke `POST /select-model` with the engine's constraints from Section 4, launch with the selected concrete model, endpoint, and effort, and record provenance under `role: "main"` in `agent/model-resolution.json`. Crush uses the explicit opt-in in Section 9.5 instead.

**Implementation note (informative):** Claude and Codex share the non-routed main-model decision, including the precedence rules in Section 5.2. Each harness still applies its own model and effort overrides and binds the result to its arguments, environment variables, and endpoints. Response validation and error handling are unchanged (Section 7.2).

For Claude main-agent selection with no CLI `--effort` override, when `CLAUDE_CODE_EFFORT_LEVEL=unset`, the harness MUST request only omitted effort by sending `supported_efforts: []` and MUST NOT send `effort_override`, even when the automatic model includes an `?effort` parameter. The harness MUST preserve `CLAUDE_CODE_EFFORT_LEVEL=unset` so Claude Code omits effort on the wire and MUST record `effort: null` in `model.resolution`.

For a declarative Goose main-agent launch, an unshadowed `copilot/auto` selector MUST invoke `POST /select-model` only when the AWF model catalogue and selector are available. The request MUST use the Goose capability entry (`provider: "copilot"`, `endpoints: ["/chat/completions"]`, and `supported_efforts: null`). The harness MUST validate the selected endpoint and effort using the shared selector helper (rejecting any non-null effort or out-of-constraint endpoint), fail closed on terminal selector errors, bind the selected wire model, clear inherited effort environment variables, and publish standard `model.resolution` provenance (`effort: null`) under `role: "main"`. Explicit pins, shadowed aliases, non-Copilot providers, a disabled catalogue, or a missing selector MUST retain compatibility passthrough.

AWF owns interpretation of `supported_efforts: null`. AWF v0.29.22 [normalizes `null` and `[]` identically](https://github.com/github/gh-aw-firewall/blob/2b9361e31a0091aaf5e43aef97d795e8c92525ac/containers/api-proxy/routing-candidates.js#L65-L69), and its [selector tests cover both inputs](https://github.com/github/gh-aw-firewall/blob/2b9361e31a0091aaf5e43aef97d795e8c92525ac/containers/api-proxy/tier-model-selector.test.js#L504-L539). Starting in v0.29.23, the [Copilot selector tests distinguish model-only `null` from verified effort omission with `[]`](https://github.com/github/gh-aw-firewall/blob/25aa5ae73f445701f6457cfeb5ea47ff96f2e784/containers/api-proxy/tier-model-selector.effort.test.js#L147-L213). Goose sends the same request on both versions.

For an OpenCode launch meeting the Section 5.2 gate, unshadowed `copilot/auto` with or without `?effort=...` MUST use the shared declarative selector with provider `copilot` and endpoint `/chat/completions`. The harness MUST bind the selected wire model and mapped effort to OpenCode's Chat Completions adapter, omit effort from the request when the selector returns `null`, and publish main-agent provenance only after the launch configuration is ready. This path remains separate from explicit task routing (Sections 6.1 and 6.2) and MUST NOT change optional roster entries or selection for other providers.

When a main-agent harness receives an unlisted concrete pin that it can bind unambiguously to a configured provider and wire API and AWF runtime recovery or `apiProxy.fallbackModels` is active for that provider, it hands the pin off to AWF rather than failing with `model_unavailable` (see [Model Alias Format Specification §8.8 rule 3](/gh-aw/specs/model-alias-specification/#88-runtime-resolution-and-provider-prefixed-aliases)).

### 8.2 Threat Detection

Shared bypasses and compatibility paths follow Sections 5.1 and 5.2. During the threat-detection phase, `POST /select-model` applies ONLY when the effective detector model is an explicit or inherited, unshadowed `auto` value.

- An empty or omitted detector model retains the lightweight built-in `detection` default ([Model Alias Format Specification §9.2](/gh-aw/specs/model-alias-specification/#92-meta-aliases)) and MUST NOT invoke `POST /select-model` solely because detection is running.
- Local selector diagnostics MUST identify `role=detection`. The harness MUST NOT write the main-agent `agent/model-resolution.json` record.
- Phases other than `agent` or `detection` MUST bypass the selector.

### 8.3 Sub-Agents

Shared bypasses and compatibility paths follow Sections 5.1 and 5.2. Automatic sub-agent selection across built-in engines (`claude`, `codex`, `copilot` CLI and SDK, and `pi`) MUST use one shared selection path (`selectSubagentModelFromAWF` over `selectModelFromAWF`). That shared path enforces:

- **Reserved name `main`**: Workflow-declared sub-agents named `main` MUST be rejected, including when they declare no model.
- **Parent inheritance**: A sub-agent with no model declaration (or Claude/Codex explicit `inherit`) inherits the resolved parent model and MUST make zero `POST /select-model` calls.
- **Gating and scoping**: Enforces the Section 5.2 gate, `models.auto` shadowing, and provider-prefix matching against the parent's configured provider before calling AWF.
- **Answer validation and deferred provenance**: Applies Section 7.2 validation on every answer and lets each engine supply only its request constraints, apply the selected model and effort to the child definition, and publish `resolved` provenance (preserving AWF's `selection_source`, `"router"` or `"tier_fallback"`) under `role: <child-name>` only after applying or staging succeeds.
- **Explicit router values on inline sub-agents (AWF v0.29.25+)**: Inline sub-agents on built-in engines (`copilot` CLI and SDK, `claude`, `codex`, and `pi`) MAY declare `router` (`objective: "auto"`), `router/economy` (`"economy"`), `router/balanced` (`"balanced"`), or `router/robust` (`"robust"`). The compiler MUST enforce AWF sandboxing, an enabled model catalogue, AWF and `apiProxy` v0.29.25+, compatible runtime/auth/provider/launcher (excluding token-broker auth, connector inference wire-model overrides, custom native targets, unsupported providers, and custom launchers), a closed `sandbox.agent.images` `router` role when configured, non-empty prompt content, staged admission of at most 16 distinct non-`main` roles, and rejection of query parameters or unknown `router/*` values. The existing inline sub-agent host setup step stages each admitted routed inline sub-agent's static prompt conversation and effective provider (`copilot`, `openai`, or `anthropic`) into a private host file referenced by `apiProxy.routing.subagentsFile` with `experimental.modelRouting: true`, whether the main agent is routed or pinned. The 16-role limit applies to staged prompt/conversation admission; it does not limit the complete sidecar-backed role metadata used for router selection, warnings, or reported declarations. When the sidecar is active, that metadata MUST retain every valid admitted automatic role, including valid automatic roles whose prompts were not staged because the admission cap was reached. At launch, `selectSubagentModelFromAWF` MUST recognize explicit router values before engine provider-prefix checks, require `model_selector.router_backed: true` with an enabled catalogue and supported provider, send `objective` and `role` to `POST /select-model`, and fail closed (including on `unsupported_provider` or disabled selector) rather than forwarding a literal `router/...` string upstream. When `awf-router` is already active, repository-tracked sub-agents declaring explicit router values MAY use router-backed `POST /select-model` without enabling `experimental.modelRouting` at compile time, while Claude repository agents MUST remain warned and skipped.
- **Unifying `model: auto` on sub-agents with router selection (AWF v0.29.25+)**: On eligible workflows without `model-routing: false` and without a shadowed `models.auto` alias, unshadowed `auto` (including matching `<provider>/auto` and `auto?effort=...`) on inline sub-agents follows the same router-backed path as `model: router`: the compiler enables `experimental.modelRouting: true`, stages eligible `auto` sub-agents' static prompt conversations and providers in `apiProxy.routing.subagentsFile` after any explicit router sub-agents, subject to the 16-role staged prompt/conversation admission cap, and `selectSubagentModelFromAWF` sends `objective: "auto"`, valid `role`, and any `effort_override` to `POST /select-model` when `model_selector.router_backed: true` and `model-routing: false` is not set. While the sidecar is active and routing is enabled, valid automatic roles beyond the cap MAY use the running router and MUST be reported under their effective role names (the filename stem for Codex, otherwise the declared name or filename stem), but MUST NOT be treated as staged prompts. Warnings and reported role declarations MUST use this same routing decision rather than recomputing the staged list. An older version that cannot stage automatic prompts does not by itself remove these roles from an active router's metadata. When `model-routing: false` is set, `models.auto` is shadowed, or the workflow or role is ineligible for sub-agent routing, the compiler MUST roll back cleanly to non-routed `auto` behavior without compilation errors, and runtime selection MUST omit `objective` and `role` when `model-routing: false` is active or `model_selector.router_backed` is not true. When `awf-router` is already active and `model-routing: false` is not set, repository-tracked sub-agents declaring unshadowed `auto` MUST also send `objective: "auto"` (and `role` when valid) without enabling `experimental.modelRouting` at compile time, while Claude repository agents MUST remain warned and skipped.

**Pi default child sessions (`T-MAF-098`)**: When Pi has `engine.child-sessions: true`, the engine advertises `child-sessions`, and no workflow-declared Pi agents exist, Pi MUST expose only a `default` child-session target. The default child MUST use the parent session's active provider, model ID, and resolved model, and MUST make zero `POST /select-model` calls. Default child sessions MUST remain ephemeral, MUST NOT enable recursive delegation or persistence, and MUST preserve the parent's tool, permission, inference, endpoint, effort, and other launch restrictions. When workflow-declared Pi agents exist, their existing declarations and behavior MUST remain unchanged.

---

## 9. Engine-Specific Notes

All built-in engines inherit the Section 4 capability table (endpoints, `candidate_models`, `supported_efforts`, `effort_min_versions`, and `effort_map`) and Sections 5 through 8. The subsections below specify only engine-specific launch, effort, and conflict rules.

### 9.1 Copilot (CLI and SDK)

- **Main-first scoping (CLI)**: The harness MUST resolve the main launch before selecting Copilot CLI sub-agents. A CLI sub-agent declaring explicit unshadowed `auto` restricts selection to the session's configured provider, active wire endpoint (including when inferred or using the CLI default), and the main model's family when identifiable. An unknown main-model family omits only the family constraint and MUST NOT relax provider or endpoint constraints.
- **Session effort constraint (CLI)**: Copilot CLI cannot set a separate effort in a generated sub-agent definition. When a session effort is configured, the selector MUST require that effort and exclude omission. When no session effort is configured, selection MUST allow only the CLI's actual default (`medium` for reasoning-capable models on the pinned CLI) or omission for an effort-free model; the harness MUST NOT select an effort and discard it. A child explicitly requesting a different effort from the session fails resolution. `auto?effort=auto` requests no override; the native CLI flag `--reasoning-effort auto` is invalid and prevents child selection.
- **Definition rewrites and repository children (CLI)**: Only automatic children receive rewritten definitions. A terminal selector error stops startup for a workflow-declared child, while a repository child is warned and left unchanged.
- **Reserved `main` in both drivers**: Both Copilot CLI and Copilot SDK drivers MUST reject a workflow-declared sub-agent named `main` (even without a model) and warn and skip model resolution (recording no child provenance) for a repository child named `main`.
- **Mixed families and provider-registration endpoint binding (SDK)**: A Copilot SDK sub-agent declaring explicit unshadowed `auto` (including a configured `<provider>/auto` prefix and optional `?effort=...`) uses the shared selection path without restricting `candidate_models` to the main model's family. The selector request MUST constrain `endpoints` to the routing endpoints backed by the SDK's registered `NamedProviderConfig` entries for that provider (for example, `/responses` and `/chat/completions` when `copilot-responses` and `copilot-completions` are registered; only `/chat/completions` or only `/responses` for a single-wire-API native OpenAI registration; only `/v1/messages` for native Anthropic). A child MUST NOT be qualified onto an SDK provider whose bound wire API does not match the selected endpoint.
- **SDK model registration, per-agent effort, and provenance (SDK)**: After sibling pins are qualified and any catalog refresh completes, the harness MUST bind each selected wire model to a matching SDK provider registration, ensure its `{ id, provider }` entry is present in `inference.models` without making sibling bare pins ambiguous, forward any non-null selected effort to the custom agent's `reasoningEffort` field in `agents.definitions`, and omit `reasoningEffort` when AWF returns `effort: null`. If AWF returns `effort: null` for the exact same qualified model as the main session while the main session sets a non-null `reasoningEffort`, the harness MUST reject the selection with `no_eligible_candidate` rather than silently inheriting the session effort. Unloadable agent files (such as malformed `tools`) MUST be skipped before selection. The harness MUST publish `resolved` provenance under the child's role in `usage/aw_session.jsonl` only after the SDK provider and sub-agent environment contracts are bound and validated. A terminal selector error stops startup for a workflow-declared child and warns while falling back to the session model for a repository child.

### 9.2 Claude

- **Main-launch reflection refresh**: The Section 5.2 refresh behavior applies only to the specified non-routed, sandboxed native Anthropic Claude main launch in the `agent` phase. It does not apply to routed launches, detection, configured models, authored defaults, disabled catalogues, other providers, or any launch with an effective `ANTHROPIC_MODEL` or `GH_AW_MODEL_FALLBACK`.
- **Scoping**: Inline sub-agents declaring unshadowed `auto` (with optional same-provider prefix and `?effort=`) stay within the parent's configured provider alongside Claude's Section 4 defaults.
- **Environment override**: If `CLAUDE_CODE_EFFORT_LEVEL` is set in the final Claude launch environment, child selection MUST match that override (including omission for `auto` or `unset`), even when per-agent effort is available.
- **Per-agent effort and version compatibility**: Without an environment override, Claude Code 2.1.257+ MUST write a non-null selected effort into both the generated workspace agent definition and the bare-mode plugin copy when used, and omit the effort field when AWF returns `null`. Older Claude Code versions without an override MUST request `supported_efforts: []` with omission allowed. An explicit child `?effort=` value MUST be honored or rejected with a diagnostic.
- **CLI `--effort` session default**: The CLI `--effort` flag is a session default, not a per-agent override. Without an environment override, a non-null CLI default applies only when a child without its own effort selects the same concrete model as the main agent:
  - On Claude Code 2.1.257+, where the first request already offered all supported Claude efforts, an omitted-effort answer means that model supports none of them; the harness MUST fail directly with a failed `model.resolution` record (`no_eligible_candidate`) without making a second request.
  - On older Claude Code, where the first request sent `supported_efforts: []`, the harness MUST confirm with AWF that the exact selected model admits the inherited effort before launch; the child definition omits the effort field and provenance records the inherited value.
- **Tracked repository agents**: The Claude selector MUST NOT modify, call AWF for, or record a resolved model for a tracked repository agent declaring built-in `auto`; the harness warns that the file is unchanged.

### 9.3 Codex

- **Authored main default**: For a non-routed main launch meeting the Section 5.2 gate, if no model is supplied by the workflow, CLI, or top-level `config.toml`, Codex MUST resolve an authored `models[""]` through the model catalogue and pass the resulting wire model as `--model` without calling `POST /select-model`. An explicit CLI or top-level TOML model pin MUST NOT be replaced by the default alias.
- **Provider prefix matching**: Unprefixed `auto` or `auto?effort=...` uses the configured provider. A prefixed selector MUST match that provider (`openai/auto` for OpenAI, `copilot/auto` for GitHub Copilot); a mismatched prefix (such as `copilot/auto` on an OpenAI run) MUST fail before making a selector request.
- **Required explicit effort**: Alongside Codex's Section 4 defaults, workflow-declared Codex sub-agents MUST send `allow_no_effort: false`, because omitting `model_reasoning_effort` in a TOML role can inherit the parent or spawn-default effort. An explicit `none` effort is distinct from omission; an explicit `?effort=` constrains selection.
- **Staged TOML role**: Codex MUST write both `model` and `model_reasoning_effort` to the generated TOML role and publish `resolved` provenance under the child's role only after role staging succeeds.

### 9.4 Pi

- **Routed main endpoint**: When `apiProxy.routing.endpoints` is present, Pi MUST honor AWF's selected endpoint for the main agent even if Pi's local model catalogue prefers another API, stopping before launch on conflict with `engine.config.model.api`. Without endpoint constraints (or with a warning when the runtime AWF configuration file is absent), Pi keeps catalogue-based API resolution and verifies the endpoint against AWF.
- **Non-routed main effort and capability evidence**: For a non-routed Pi main launch selected by `POST /select-model`, the implementation MUST apply the selected effort as gateway-model capability evidence (using the Section 4 `effort_map`) even when `/reflect` or Pi's local catalog is stale or lacks that capability, taking precedence over `engine.config.model.reasoning`. An omitted effort (`effort: null`) MUST disable reasoning and prevent Pi from supplying a default thinking level. Explicit thinking-level requests and configured `thinkingLevelMap` entries MUST retain precedence. For a resumed durable SDK main agent only, the current AWF selection takes precedence over model-specific settings (matching the SDK driver's effective-thinking resolver); this resume precedence MUST NOT be applied to CLI or RPC main agents.
- **Sub-agent metadata**: Selected endpoint and thinking level MUST be applied to child model metadata, using the selection as capability evidence when local metadata is absent; missing capability metadata MUST NOT be treated as an explicit negative capability. Both `none` and `null` MUST disable child thinking explicitly rather than inheriting a shared default.
- **Shared gateway entry conflicts and bounded retry**: Pi shares one gateway entry per model ID across main and child consumers. Compatibility MUST be evaluated using each consumer's effective thinking level (inherited arguments, model-specific settings, and shared default); an unused catalogue mapping MUST NOT reject compatible selections, and applying a selection MUST NOT change the wire effort of a pinned sibling.
  - When only the main agent uses the selector, the implementation MUST reject a main selection that would change the effective reasoning of an explicitly configured child sharing that entry.
  - When an automatic child selection conflicts with the endpoint or effective reasoning settings of the main agent, a pinned, inherited, or alias-resolved child, or an earlier accepted automatic child, the implementation MUST retry with AWF over the same provider's advertised alternative model IDs, retaining the original constraints and AWF policy, excluding already rejected model IDs, and remaining bounded by advertised candidates. Main, pins, and earlier accepted children MUST NOT be reselected, and only the accepted choice is recorded.
  - If no compatible alternative exists or a conflict cannot be resolved by reselecting an automatic child, startup MUST fail with an actionable error identifying the conflicting model ID and incompatible settings.
- **Child-session opt-in and default target**: Pi MUST honor the §4.3 capability gate and main-agent-only environment scope. With the opt-in and an empty declared-agent manifest, the managed `subagent` tool MUST permit `agent: "default"` only. The child launch MUST bind the parent active provider and model ID, use the resolved parent model without automatic selection, and retain compiler-managed restrictions. Default children MUST be isolated and ephemeral, MUST NOT load delegation recursively, and MUST NOT persist a session. A non-empty declared-agent manifest MUST continue to select only the declared agents.

### 9.5 Crush

- **Provider and endpoint**: Crush automatic non-routed selection requires an explicit, unshadowed provider-qualified `auto` model such as `copilot/auto`. An omitted model or bare `auto` does not opt in. Crush MUST use AWF `POST /select-model` only with the GitHub Copilot provider and MUST accept a selected result only when its endpoint is `/chat/completions`.
- **Task routing**: An explicit router value requires a routing-capable Crush definition, the default GitHub Copilot target, an enabled catalogue, and AWF and `apiProxy` v0.29.22 or newer. The harness MUST validate the required selection from `/reflect`, whether ranked or from AWF fallback, stop on a missing or incompatible choice, and not call `POST /select-model`. It MUST attempt to publish the applied choice as `model_routing.outcome` before launch.
- **Selection and launch binding**: For non-routed launches, the Crush harness uses `selectDeclarativeModelFromAWF` with engine `crush`, the configured model, the provider, and reflection data. A successful task route or tier selection MUST bind the selected model to Crush's Chat Completions `awf-proxy` provider, even if a fixed pin to that model would use Responses.
- **Effort handling**: Both paths MUST configure selected reasoning metadata and pass `--reasoning-effort` only when the selected effort is non-null. A null effort MUST omit that flag. The non-routed path supports the `effort` model parameter only.
- **Provenance and failure handling**: The harness MUST attempt to publish selector provenance before launch. The shared session writer is best effort. Selector failures, unsupported endpoints, and an empty eligible pool MUST prevent launch and attempt to record failed provenance.
- **Compatibility**: Concrete pins and existing compatibility paths remain unchanged.

### 9.6 Goose

Goose is a declarative, non-routed selector engine. Its capability entry permits only the Copilot provider, `/chat/completions`, and `supported_efforts: null` (model-only selection without reasoning effort on AWF v0.29.23+, keeping strict omitted-effort selection on AWF v0.29.22). A Goose harness MUST use the shared selector path for an unshadowed `copilot/auto` selector only when the AWF model catalogue and `model_selector` are available.

The harness MUST validate the selector answer through the shared helper, fail closed on terminal selector errors, bind the selected wire model, and clear inherited effort environment variables before launch. It MUST publish the standard `model.resolution` provenance record after successful binding.

Explicit model pins, shadowed aliases, non-Copilot providers, a disabled model catalogue, and a missing selector MUST bypass selection and preserve compatibility passthrough.

---

## 10. Compliance Testing

### 10.1 Conformance Test IDs

All conformance tests listed below (`T-MAF-060` through `T-MAF-098`) are **Required** for conforming implementations. `T-MAF-060` through `T-MAF-080` originated in the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/) (versions 1.9.0 through 1.16.0); their IDs are preserved verbatim here so existing test suites and implementation references continue to resolve.

#### 10.1.1 Shared Selector Contract

- **T-MAF-080**: Out-of-constraint selector answers (provider, endpoint, candidate model, effort override, disallowed omission, or unsupported effort) are rejected by the shared selector helper and produce matching failed `model.resolution` events in `usage/aw_session.jsonl` across Claude, Codex, Copilot CLI, Copilot SDK, and Pi.

#### 10.1.2 Pi Selection Tests

- **T-MAF-060**: A sandboxed Pi sub-agent with unshadowed `auto`, `copilot/auto`, `github-copilot/auto`, or `auto?effort=...`, AWF v0.29.22+ advertising `model_selector`, and an enabled catalogue invokes `POST /select-model`; the request contains Pi endpoint and supported-effort constraints.
- **T-MAF-061**: Pi automatic-selector efforts accept `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max` for supported Pi versions; Pi 1.0 to 1.2 omits or rejects `max`. Ordinary alias parsing and validation remain unchanged.
- **T-MAF-062**: A successful Pi child selection applies the selected concrete endpoint and thinking level to child metadata and records provenance with `role` equal to the child name, configured selector, resolved model, effort, tier, and `selection_source`.
- **T-MAF-063**: A child with no model declaration inherits the resolved parent and produces zero `POST /select-model` calls.
- **T-MAF-064**: Shadowed `models.auto`, catalogue-disabled or older-AWF runs, unsandboxed execution, and concrete child pins make zero selector calls. An `unsupported_provider` selector response preserves compatibility resolution.
- **T-MAF-065**: `no_eligible_candidate`, `catalog_unavailable`, and request failures do not trigger wildcard guessing; the eligible selector path fails before child launch.
- **T-MAF-066**: Automatic Pi children sharing a model ID with the main agent or a pinned, alias-resolved, or automatic sibling retain compatible selections, including when initial capability metadata is absent. Incompatible automatic choices are retried through AWF with the original constraints and rejected model IDs excluded. A compatible alternative is used and recorded in the unified session; when no compatible alternative exists, the shared-entry conflict still prevents launch.
- **T-MAF-067**: A sub-agent named `main` is rejected.
- **T-MAF-068**: A non-routed Pi main launch applies selected `medium`, `xhigh`, `none`, and null efforts correctly, including endpoint selection, gateway settings, stale capability metadata, and unified-session selection provenance; `none` maps to `off`, null disables default thinking, and explicit Pi thinking overrides retain precedence. An incompatible child pin sharing the main gateway entry is rejected, while compatible pins and inherited choices continue to work.

#### 10.1.3 Codex Sub-Agent Tests

- **T-MAF-069**: An eligible Codex `auto` child requests `/responses`, the configured provider and supported efforts, and excludes omitted-effort selections. An explicit child effort is enforced.
- **T-MAF-070**: Codex writes the selected model and effort to the child's TOML role and publishes the applied choice under that child's role. An invalid selection or role-staging failure produces no successful selection record.
- **T-MAF-071**: Codex inheritance, concrete child pins, reserved names, and compatibility paths do not invoke the selector. A mismatched provider prefix fails without a selector request. An `unsupported_provider` response retains compatibility resolution.

#### 10.1.4 Copilot CLI Sub-Agent Tests

The Copilot harness regression suite (`actions/setup/js/copilot_harness.test.cjs`) exercises these runtime cases:

- **T-MAF-072**: Main selection precedes child selection. The request keeps the configured provider and active endpoint, including when the wire API is inferred or uses the CLI default. It adds a family constraint for a known main model and omits only that constraint for an unknown model.
- **T-MAF-073**: An explicit session effort excludes omission and other effort values. Without a flag, the CLI's default `medium` and omission for an effort-free child both remain eligible; `auto?effort=auto` requests no override. An invalid native effort flag prevents child selection.
- **T-MAF-074**: Only the automatic child receives a rewritten definition. Its applied model and effort are recorded under its role in the unified session. Omitted and inherited models make no selector calls.
- **T-MAF-075**: An incompatible selector result stops a workflow-declared child but leaves a repository child unchanged with a warning. `unsupported_provider` keeps legacy resolution.
- **T-MAF-076**: A workflow declaration named `main` fails, including without a model. A repository declaration named `main` produces a warning but no child resolution record in either Copilot driver.

#### 10.1.5 Claude Sub-Agent Tests

- **T-MAF-077**: Claude inline `auto` selects a Claude Messages model on the configured provider. A session-wide `medium` override governs the child even when per-agent effort is available.
- **T-MAF-078**: Without an override, Claude Code 2.1.257+ receives selected effort in the generated workspace and bare-mode copies, or has no effort field when AWF selects omission. Older versions request only omitted effort. When a child without its own effort lands on the main model under a CLI `--effort` default, Claude Code 2.1.257+ fails directly with a failed `model.resolution` record without a second request, while older versions confirm the exact model and effort with AWF. The unified session records the resulting effort under the child role, and an incompatible explicit effort fails before launch.
- **T-MAF-079**: A tracked Claude repository agent with built-in `auto` is left unchanged, warns, and makes no selector call or resolved-model record.

#### 10.1.6 Copilot SDK Sub-Agent Tests

The Copilot harness and SDK session regression suites (`actions/setup/js/copilot_harness.test.cjs`, `actions/setup/js/copilot_sdk_session.test.cjs`, `actions/setup/js/engine_subagent_models.test.cjs`) exercise these runtime cases:

- **T-MAF-081**: Mixed model families and endpoints on GitHub Copilot SDK (`copilot-responses` and `copilot-completions`) bind the selected wire model to the matching SDK provider registration, populate `inference.models` without making sibling bare pins ambiguous, populate `agents.definitions`, and publish `model.resolution` under the child role in `usage/aw_session.jsonl` only after binding succeeds.
- **T-MAF-082**: Single-wire-API native OpenAI and native Anthropic SDK registrations narrow the selector request to the bound endpoint (for example, `/chat/completions` when `openai` binds `completions`), never send a Responses-only child down a Chat Completions binding, and verify the actual SDK `createSession` configuration (`inference.providers`, `inference.models`, `agents.definitions`).
- **T-MAF-083**: Selected per-agent effort is applied to `CustomAgentConfig.reasoningEffort` (or omitted for effort-free selections); an omitted-effort answer matching the main model while the main session sets a reasoning effort fails with `no_eligible_candidate`; invalid repository-agent effort warns without aborting; unloadable agent files are skipped before selection; and explicit pins, omitted or `inherited` models, reserved `main`, shadowed `models.auto`, `engine.model-catalog: false`, `unsupported_provider`, and older-AWF or unsandboxed runs preserve existing behavior.

#### 10.1.7 OpenCode Selection Tests

- **T-MAF-084**: OpenCode restricts automatic Copilot selection to Chat Completions, binds the selected wire model and mapped or omitted effort in the launch configuration, preserves the optional roster, and records the applied selection in `usage/aw_session.jsonl`. Explicit pins, other providers, shadowed `models.auto`, disabled catalogs, and older AWF proxies retain their existing behavior.

#### 10.1.8 Crush Declarative Engine Tests

The Crush workflow and model-routing regression suites exercise these runtime cases:

- **T-MAF-085**: Crush automatic selection invokes `POST /select-model` through `selectDeclarativeModelFromAWF` only for the GitHub Copilot provider, requests `/chat/completions`, and preserves the configured model and reflection inputs.
- **T-MAF-086**: A selected model whose name suggests another API is still forced to `/chat/completions`; an unsupported endpoint or empty eligible pool fails closed before launch and records failed provenance.
- **T-MAF-087**: A null selected effort omits `--reasoning-effort`; a non-null effort configures the corresponding reasoning metadata and CLI argument.
- **T-MAF-088**: Successful selection binds the selected model to Crush's `awf-proxy` OpenAI-compatible provider and publishes selector provenance before launch. Concrete pins and compatibility paths remain unchanged.

#### 10.1.9 Goose Selection Tests

- **T-MAF-089**: An eligible Goose `copilot/auto` selection sends `/chat/completions` with `supported_efforts: null`, validates the selected endpoint and effort through the shared helper (accepting `effort: null` and rejecting any non-null effort or incompatible endpoint), binds the selected wire model, clears inherited effort environment variables, publishes standard `model.resolution` provenance, fails closed on terminal selector errors, and preserves compatibility passthrough for explicit pins, shadowed aliases, non-Copilot providers, a disabled catalogue, or a missing selector.

#### 10.1.10 Aider Task Routing Tests

- **T-MAF-090** (`TestAiderTaskRoutingCompatibility`): Explicit Aider routing rejects unsupported imports, providers, custom targets, disabled catalogues, unsandboxed execution, old AWF or proxy images, and deprecated nested routing. Fixed, omitted, and non-routed automatic models retain their existing behavior.
- **T-MAF-091** (`TestAiderTaskRoutingCompileToLaunch`): The compiler emits Aider's ranking and fallback constraints. For a ranked result and a `no_route` fallback, launch applies the `/reflect` model, Chat Completions endpoint, and selected or omitted effort, makes zero `/select-model` calls, and records the applied choice and AWF provenance in `usage/aw_session.jsonl`. Missing or incompatible selections stop launch.

#### 10.1.11 Claude Main Reflection Refresh Tests

- **T-MAF-092**: For a qualifying non-routed, sandboxed native Anthropic Claude main launch in the `agent` phase, with `AWF_REFLECT_ENABLED=1`, an enabled model catalogue, no effective `ANTHROPIC_MODEL` or `GH_AW_MODEL_FALLBACK`, and no authored `models[""]` alias, a failed initial `/reflect` read is refreshed exactly once. A successful refreshed response containing `model_selector` permits model and effort selection; a successful legacy response without `model_selector` is not refreshed; two failed reads preserve compatibility launch and emit a diagnostic; a terminal selector result is not retried or replaced by fallback; and catalogue-disabled, authored-default, detection, routed, configured-model, and other-provider paths do not refresh.

#### 10.1.12 Routed Claude and Codex Main-Launch Endpoint Tests

- **T-MAF-093**: A routed Claude main launch with runtime `apiProxy.routing.endpoints` constrained to `/v1/messages` accepts a compatible AWF-selected endpoint and launches only on `/v1/messages`; a mismatched AWF-selected endpoint is rejected before launch. When the runtime AWF configuration is missing, legacy endpoint reconciliation is preserved with a warning.
- **T-MAF-094**: A routed Codex main launch with runtime `apiProxy.routing.endpoints` constrained to `/responses` accepts a compatible AWF-selected endpoint and launches only on `/responses`; a mismatched AWF-selected endpoint is rejected before launch. When the runtime AWF configuration is missing, legacy endpoint reconciliation is preserved with a warning.
- **T-MAF-095**: A routed Codex launch with a malformed or unreadable runtime AWF configuration is rejected before startup.

#### 10.1.13 DeepSeek Harness Task Routing Tests

- **T-MAF-096** (`TestDeepSeekTaskRoutingCompileToLaunch`): The compiler emits DeepSeek Harness's endpoint and effort constraints. The launcher binds each compatible `/reflect` protocol and preserves effort omission, records the applied choice in `usage/aw_session.jsonl`, and makes zero `/select-model` calls. Explicit `none` stops launch.

#### 10.1.14 OpenCode Task Routing Tests

- **T-MAF-097** (`TestOpenCodeTaskRoutingCompiler`, `TestOpenCodeHarnessModelSelectionUnifiedSession`): The compiler constrains explicit OpenCode routes to Copilot Chat Completions and supported efforts. The harness binds the routed lead model and selected effort, or clears the internal effort setting to omit `reasoning_effort` from the request, without a `/select-model` request. It records the applied choice in `usage/aw_session.jsonl` and rejects a Responses route before launch.

#### 10.1.15 Pi Child-Session Tests

- **T-MAF-098**: The compiler emits `GH_AW_CHILD_SESSIONS=1` exactly once only for an opted-in, capability-supporting main-agent launch; rejects the opt-in for an unsupported engine; and does not expose the flag to non-main phases. Pi exposes `agent: "default"` only when no named agents are declared, launches that child with the parent's active provider and model ID without `POST /select-model`, preserves tool and permission restrictions, prevents recursive delegation and persistence, and leaves existing declared Pi agents unchanged.

---

## 11. Sync Notes

This table maps specification sections to their primary implementation files and regression suites.

**Last verified**: 2026-12-10

| Spec Section | Description | Implementation File(s) |
|---|---|---|
| §4 Engine Capability Table | Static engine capabilities and build-time generation | `pkg/workflow/data/engines/`, `.github/workflows/shared/`, `scripts/generate_model_routing_engines/` |
| §4.3, §6.2 Compiler Routing Constraints | Workflow narrowing, `apiProxy.routing.endpoints`, `supportedEfforts`, and AWF version gates | `pkg/workflow/model_routing_endpoints.go`, `pkg/workflow/model_routing.go` |
| §6.1, §6.2 Aider | Explicit Copilot routing eligibility, Chat Completions binding, and fail-closed route validation | `pkg/workflow/model_routing.go`, `pkg/workflow/model_routing_targets.go`, `.github/workflows/shared/aider.md`, `actions/setup/js/awf_model_routing.cjs`, `pkg/workflow/aider_workflow_test.go`, `pkg/workflow/aider_provider_test.go` |
| §6.1, §6.2 OpenCode | Explicit Copilot routing eligibility, Chat Completions binding, and fail-closed route validation | `.github/workflows/shared/opencode.md`, `pkg/workflow/opencode_workflow_test.go` |
| §5, §7, §8 Shared Selector Path | `parseAutomaticModelSelector`, `getAWFSelectorConstraints`, `selectModelFromAWF`, `selectSubagentModelFromAWF`, and answer validation | `actions/setup/js/awf_model_routing.cjs`, `actions/setup/js/awf_model_routing.test.cjs` |
| §9.1 Copilot CLI & SDK | Main-first selection, session effort, SDK provider/endpoint/effort binding, reserved `main` | `actions/setup/js/copilot_harness.cjs`, `actions/setup/js/copilot_sdk_session.cjs`, `actions/setup/js/copilot_harness.test.cjs`, `actions/setup/js/copilot_sdk_session.test.cjs` |
| §8.1, §9.2 Claude | Main-agent omitted-effort handling for `CLAUDE_CODE_EFFORT_LEVEL=unset`, inline sub-agent selection, CLI `--effort`, and version gating | `actions/setup/js/claude_harness.cjs`, `actions/setup/js/claude_harness.test.cjs`, `actions/setup/js/engine_subagent_models.cjs`, `actions/setup/js/claude_runtime.cjs`, `actions/setup/js/engine_subagent_models.test.cjs` |
| §9.3 Codex | Provider matching, required explicit effort, TOML role staging | `actions/setup/js/engine_subagent_models.cjs`, `actions/setup/js/engine_subagent_models.test.cjs` |
| §9.4 Pi | Main-launch capability evidence, `none` to `off`, sub-agent metadata, shared-entry conflict retry | `actions/setup/js/pi_models_json.cjs`, `actions/setup/js/pi_runtime.cjs`, `actions/setup/js/pi_models_json.test.cjs` |
| §9.5 Crush | Copilot-only non-routed selection, Chat Completions binding, effort handling, provenance, and compatibility paths | `.github/workflows/shared/crush.md`, `pkg/workflow/crush_workflow_test.go`, `actions/setup/js/awf_model_routing.test.cjs` |
| §8.1, §9.6 Goose | Declarative non-routed selection, shared selector validation, wire-model binding, effort-environment clearing, and provenance | `.github/workflows/shared/goose.md`, `actions/setup/js/awf_model_routing.cjs`, `pkg/workflow/goose_workflow_test.go`, `pkg/workflow/goose_runtime_test.go` |
| §6.2, §10.1.12 Claude and Codex Routed Main Launch | Runtime AWF configuration loading, fixed `/v1/messages` and `/responses` endpoint binding, configured-endpoint enforcement, legacy missing-config reconciliation warning, and malformed/unreadable-config refusal | `actions/setup/js/awf_model_routing.cjs`, `actions/setup/js/claude_harness.cjs`, `actions/setup/js/claude_harness.test.cjs`, `actions/setup/js/codex_harness.cjs`, `actions/setup/js/codex_harness.test.cjs` |
| §6.2, §10.1.13 DeepSeek Harness (T-MAF-096) | Explicit Copilot task routing, `/reflect` binding for all supported protocols, effort omission and explicit `none` rejection, and applied-choice provenance without a second selection | `.github/workflows/shared/deepseek-harness.md`, `pkg/workflow/deepseek_workflow_test.go` |
| §3, §6.1 Adaptive Routing | `model-routing.adaptive` precedence, eligibility, compatibility rejection, trusted-run recording, history-based selection, and isolated history branches | `pkg/workflow/adaptive_routing.go`, `docs/src/content/docs/reference/adaptive-routing.md`, `.github/aw/syntax-engine.md`, `actions/setup/js/prepare_routing_history.cjs`, `actions/setup/js/push_routing_history.cjs`, routing-history contract and focused parser/compiler/runtime tests |

---

## 12. References

### Normative References

- **[RFC 2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997. <https://www.ietf.org/rfc/rfc2119.txt>
- **[MAF-SPEC]** [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/) (identifier syntax, parameters, alias maps, merge precedence, and explicit alias resolution)
- **[UAS-SPEC]** [Unified Agent Session Specification](/gh-aw/specs/unified-agent-session-specification/) (`model.resolution`, `model.config`, and `firewall.model_routing` event contracts)

### Informative References

- **[MODEL-ROUTING]** [Model Routing Reference](/gh-aw/reference/model-routing/)
- **[AWF-CONFIG-SPEC]** [AWF Configuration Specification](https://github.com/github/gh-aw-firewall/blob/v0.29.17/docs/awf-config-spec.md)

---

## 13. Change Log

### Version 1.13.0 (Draft)

- **Added**: Normative coverage for capability-gated Pi default child sessions, including compiler rejection for unsupported engines, main-agent-only `GH_AW_CHILD_SESSIONS=1` scope, parent provider/model inheritance with zero selector calls, non-recursive non-persistent execution, preservation of tool and permission restrictions, and unchanged behavior for workflow-declared Pi agents (§4.3, §8.3, §9.4, §10.1.15, `T-MAF-098`).

### Version 1.12.1 (Draft)

- **Changed**: Clarified that the 16-role limit is the staged prompt/conversation admission cap. Sidecar-backed routing decisions retain valid automatic roles beyond that cap for router selection, warnings, and declared role reporting, while preserving clean rollback and compatibility behavior (§8.3).

### Version 1.12.0 (Draft)

- **Added**: Defined the no-routing baseline for routed main-agent launches: resolve explicit pins and aliases, or perform an independent tier-fallback selection with `record: false`; validate the result against the provider catalogue; publish only a concrete verified baseline model; and leave the baseline unknown without failing the routed launch when selection, catalogue, or pricing evidence is unavailable (§6.3).
- **Retained**: Routed launch-model selection and all existing routing, fallback, compatibility, security, and serialization requirements.

### Version 1.11.0 (Draft)

- **Changed**: Unified unshadowed `model: auto` (including matching `<provider>/auto` and `auto?effort=...`) on inline and repository-tracked sub-agents with router-backed `POST /select-model` (`objective: "auto"` and valid `role`) on eligible AWF v0.29.25+ workflows without `model-routing: false`, with clean rollback to tier-only or compatibility behavior when opted out, shadowed, or ineligible (§7.1, §8.3).

### Version 1.10.0 (Draft)

- **Added**: Explicit `router`, `router/economy`, `router/balanced`, and `router/robust` support on inline sub-agents across Copilot CLI, Copilot SDK, Claude, Codex, and Pi (`AWF v0.29.25+`), including the single compiler-side eligibility contract, host-staged `apiProxy.routing.subagentsFile`, `objective` + `role` forwarding on router-backed `POST /select-model`, fail-closed runtime guards against literal `router/...` passthrough, and repository-tracked router sub-agent handling (§7.1, §8.3).

### Version 1.9.0 (Draft)

- **Added**: Normative coverage for top-level `model-routing.adaptive`, including precedence, supported routed workflows, trusted-run eligibility, compatibility rejection of obsolete `learning` configuration, ordinary-routing compatibility when disabled, and isolated per-workflow routing history (§3, §6.1).

### Version 1.8.0 (Draft)

- **Added**: Distinguished router-backed and tier-fallback model-resolution provenance through `selection_source` in Sections 7.2 and 7.3.

### Version 1.7.1 (Draft)

- **Changed**: Goose's declarative Copilot tier-selector entry now sends `supported_efforts: null` for effort-unaware, model-only selection on AWF v0.29.23+ (retaining strict omitted-effort selection on AWF v0.29.22 and passthrough on older proxies without `/select-model`), while rejecting any non-null effort or incompatible endpoint before launch (§4.2, §7.1, §8.1, §9.6, `T-MAF-089`).

### Version 1.7.0 (Draft)

- **Added**: On qualifying non-routed Claude main launches, an omitted model uses the authored default alias without a selector call (§5.2). Compiler and launcher tests cover override precedence, catalogue refresh and reuse, and automatic selection when no authored default is present.

### Version 1.6.1 (Draft)

- **Fixed**: Clarified Claude main-agent automatic selection when no CLI `--effort` override is present and `CLAUDE_CODE_EFFORT_LEVEL=unset`: the selector request permits only omitted effort (`supported_efforts: []` without `effort_override`), preserves `unset` for the Claude launch, and records `effort: null` in `model.resolution` (§8.1; `actions/setup/js/claude_harness.cjs`, `claude_harness.test.cjs`).

### Version 1.6.0 (Draft)

- **Added**: Explicit task routing for the main declarative Crush agent on GitHub Copilot. The launcher binds the Chat Completions model and selected or omitted effort from `/reflect`, records routing provenance, and fails closed on an invalid route without calling the tier selector (§6.1, §6.2, §9.5). The existing non-routed selector requirements (`T-MAF-085` through `T-MAF-088`) are unchanged.

### Version 1.5.0 (Draft)

- **Added**: Explicit task routing for the main declarative OpenCode agent on GitHub Copilot, with compile-time eligibility checks, fail-closed Chat Completions binding, and outbound effort omission when AWF supplies no effort (§6.1, §6.2, `T-MAF-097`).

### Version 1.4.0 (Draft)

- **Changed**: Clarified routed Claude and Codex runtime endpoint binding (§4.2, §6.2), including configured-endpoint enforcement, fixed `/v1/messages` and `/responses` engine bindings, legacy missing-configuration reconciliation with a warning, and fail-closed handling of malformed or unreadable AWF configuration.
- **Added**: Routed Claude and Codex main-launch conformance requirements `T-MAF-093` through `T-MAF-095`.
- **Added**: Bounded Claude native main-launch `/reflect` refresh behavior for the qualifying non-routed agent-phase path, including compatibility continuation after two failed reads, selector gating after a successful refresh, no refresh for successful legacy responses, no selector retry, and conformance coverage in §5.2, §9.2, and `T-MAF-092`.

### Version 1.3.0 (Draft)

- **Added**: Explicit task routing for the main declarative Aider agent on GitHub Copilot, with compile-time eligibility checks and fail-closed binding of AWF's Chat Completions route (§6.1, §6.2, `T-MAF-090` and `T-MAF-091`).

### Version 1.2.0 (Draft)

- **Added**: Goose as a declarative non-routed selector engine with Copilot-only selection, `/chat/completions` endpoint constraints, no supported reasoning efforts, shared selector validation, fail-closed terminal errors, selected wire-model binding, inherited-effort environment clearing, and standard `model.resolution` provenance.
- **Added**: Goose conformance requirement `T-MAF-089` and compatibility-path coverage for explicit pins, shadowed aliases, non-Copilot providers, disabled catalogues, and missing selectors.
- **Added**: Sections 4.2 and 8.1 specify OpenCode's non-routed Copilot selector opt-in, with conformance coverage in `T-MAF-084`.
- **Added**: Crush declarative-engine automatic non-routed tier selection through AWF `POST /select-model` for GitHub Copilot, constrained to `/chat/completions`, with selected-model binding, effort handling, pre-launch provenance, and fail-closed selector behavior (§4.2, §8.1, §9.5, §10.1.8).

### Version 1.1.0 (Draft)

- **Added**: §8.3, §9.1, and §10.1.6 (`T-MAF-081` through `T-MAF-083`) extend the shared automatic sub-agent selection path (`selectSubagentModelFromAWF`) to Copilot SDK sub-agents with mixed-family support, SDK provider-registration endpoint narrowing and model binding, per-agent `CustomAgentConfig.reasoningEffort` application, and post-binding `usage/aw_session.jsonl` provenance.

### Version 1.0.0 (Draft)

- **Added**: Standalone specification for routed and non-routed automatic model selection across main agents, threat detection, and sub-agents, built around the shared built-in engine capability table (`pkg/workflow/data/model_routing_engines.json`).
- **Moved**: Automatic-selection requirements, engine-specific selector rules, conformance tests `T-MAF-060` through `T-MAF-080` (preserving IDs), and the v1.9.0 through v1.16.0 history migrated from the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/).

### Migrated History (from Model Alias Format Specification)

The following entries record automatic-selection changes originally tracked in `model-alias-specification.md` before the 1.0.0 split:

- **MAF 1.16.0**: Consolidated automatic sub-agent selection and selector answer validation (provider, endpoints, `candidate_models`, `effort_override`, `allow_no_effort`, `supported_efforts`, and wire model ID) into one shared path (`selectSubagentModelFromAWF` over `selectModelFromAWF`) with consistent deferred `resolved` and `failed` `model.resolution` provenance across Claude, Codex, Copilot CLI, and Pi (T-MAF-080). Settled the Claude CLI `--effort` case when an automatic child lands on the main model without its own effort: Claude Code 2.1.257+ fails directly without a second selector request, while older versions that requested `supported_efforts: []` retain the AWF confirmation check (T-MAF-078).
- **MAF 1.15.0**: Defined gated Claude inline sub-agent `auto` selection (provider, endpoint, effort precedence, version compatibility, generated definitions, and unchanged tracked repository agents). Added bounded AWF reselection when a Pi automatic child conflicts with a shared gateway entry (T-MAF-066).
- **MAF 1.14.0**: Defined Copilot CLI automatic child selection within the main session's provider, endpoint, model family when known, and effective effort; reserved the Copilot child name `main` in both drivers (T-MAF-072 through T-MAF-076).
- **MAF 1.13.0**: Defined gated automatic tier selection for workflow-declared Codex sub-agents (provider, `/responses`, supported efforts, required explicit effort, TOML role staging, provenance, and compatibility paths; T-MAF-069 through T-MAF-071).
- **MAF 1.12.0**: Specified Pi main-launch application of the selected `POST /select-model` effort as gateway capability evidence, including stale `/reflect` or local-catalog handling, `none` to `off`, null-effort reasoning disablement, and precedence for explicit Pi thinking overrides (T-MAF-068).
- **MAF 1.11.0**: Defined gated automatic selection for explicit Pi sub-agent `auto` selectors via AWF v0.29.22+ `POST /select-model` (endpoint and effort constraints, Pi 1.0 to 1.2 `max` exclusion, child metadata, provenance, parent inheritance with zero selector calls, reserved `main`, and shared-entry conflicts; T-MAF-060 through T-MAF-067).
- **MAF 1.10.0**: Defined the detection-phase selector boundary: explicit or inherited unshadowed `auto` invokes `POST /select-model` with local diagnostics identifying `role=detection`, while an empty effective detector model retains the lightweight `detection` default.
- **MAF 1.9.0**: Added AWF v0.29.22+ `POST /select-model` delegation for non-routed sandboxed built-in main-agent runs (`copilot`, `claude`, `codex`, `pi`) on omitted models (without `models[""]`) and unshadowed `auto`, preserving compatibility paths for unsandboxed runs, older AWF pins, pre-AW-2a locks, `engine.model-catalog: false`, and `unsupported_provider`.

---

*Copyright © 2026 GitHub Agentic Workflows Team. All rights reserved.*
