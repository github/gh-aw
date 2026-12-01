---
title: Model Alias Format Specification
spec: true
description: Formal W3C-style specification defining the model alias format, naming conventions, URL-style parameter encoding, and fallback resolution strategies for GitHub Agentic Workflows
sidebar:
  order: 1360
---

# Model Alias Format Specification

**Version**: 1.16.0\
**Status**: Draft  
**Publication Date**: 2026-11-30\
**Editor**: GitHub Agentic Workflows Team  
**This Version**: [model-alias-specification](/gh-aw/specs/model-alias-specification/)  
**Latest Published Version**: This document

---

## Abstract

This specification defines the Model Alias Format (MAF) for GitHub Agentic Workflows (AWF). It establishes normative requirements for model identifier syntax, URL-style parameter encoding for model configuration (such as reasoning effort and temperature), and the multi-layer fallback resolution algorithm that AWF applies when selecting a concrete model at run time, before the engine starts (Section 8.8). The specification is intended for workflow authors, AWF implementors, and tool integrations that consume or produce model name strings.

## Status of This Document

This section describes the status of this document at the time of publication. This is a draft specification and may be updated, replaced, or made obsolete by other documents at any time.

This document is governed by the GitHub Agentic Workflows project specifications process.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Model Identifier Syntax](#4-model-identifier-syntax)
5. [URL-Style Parameter Encoding](#5-url-style-parameter-encoding)
6. [Defined Parameters](#6-defined-parameters)
7. [Alias Map Format](#7-alias-map-format)
8. [Fallback Resolution Algorithm](#8-fallback-resolution-algorithm)
9. [Builtin Aliases](#9-builtin-aliases)
10. [Merge Precedence](#10-merge-precedence)
11. [Validation Rules](#11-validation-rules)
12. [Compliance Testing](#12-compliance-testing)
13. [Safeguards](#13-safeguards)
14. [Sync Notes](#14-sync-notes)
15. [Norms](#15-norms)
16. [Operations](#16-operations)
17. [Appendices](#appendices)
18. [References](#references)
19. [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

AWF workflows must specify the LLM model that an AI engine invokes during execution. Model names are version-specific, provider-specific, and vary substantially across the Copilot, Anthropic, OpenAI, and Google ecosystems. The Model Alias Format addresses three interrelated problems:

1. **Portability**: A workflow written against `sonnet` runs on whatever the current Anthropic Sonnet model is, without requiring edits when models are updated.
2. **Configurability**: Model-level knobs such as reasoning effort and sampling temperature must be expressible inline, without adding new frontmatter fields for every parameter.
3. **Resilience**: When a preferred model is unavailable, AWF MUST attempt alternative candidates in a deterministic order before failing.

### 1.2 Scope

This specification covers:

- Syntax of a single model identifier string (bare name, provider-scoped name, glob pattern, URL-encoded parameters)
- Encoding rules for URL-style query parameters on a model name
- The alias map YAML format used in workflow frontmatter (`models:` key)
- The multi-layer merge and recursive resolution algorithm
- Semver-aware glob match ranking
- Builtin aliases shipped with AWF
- Normative validation rules applied at compile time and at runtime

This specification does NOT cover:

- Engine-specific API call construction (how parameters are forwarded to the provider REST API)
- Token budgets, cost accounting, or AI Credits billing (see [AI Credits Specification](/gh-aw/specs/ai-credits-specification/))
- Model capability detection at runtime
- Model routing logic within the Copilot gateway

### 1.3 Design Goals

The Model Alias Format:

1. Uses familiar URL query-string syntax so parameters are human-readable and require no new YAML keys.
2. Is backward-compatible: a plain model name without parameters is a valid identifier.
3. Supports recursive alias resolution to allow layered abstractions (`auto` → `large` → `sonnet`).
4. Is extensible: new parameters MAY be added without changing the core syntax.
5. Preserves the `vendor/model` convention already established in the AWF engine layer.

---

## 2. Conformance

### 2.1 Conformance Classes

**Conforming AWF implementation**: An implementation that satisfies all MUST/SHALL requirements in this specification, including correct parsing, resolution, and validation of model alias strings.

**Partially conforming implementation**: An implementation that correctly parses and resolves model identifiers (Sections 4–8) but does not implement the full parameter set defined in Section 6.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

### 2.3 Compliance Levels

- **Level 1 – Syntax**: Correct parsing of model identifier strings including parameters (Sections 4–5)
- **Level 2 – Resolution**: Full alias map format, merge precedence, and fallback resolution (Sections 7–10)
- **Level 3 – Complete**: Full parameter set, validation, and error reporting (Sections 6, 11)

---

## 3. Terminology

**Model Identifier**: A string that names a concrete or abstract LLM model. May include URL-style parameters.

**Bare Identifier**: A model identifier that has no slash and no query string. Examples: `gpt-5`, `sonnet`, `auto`.

**Provider-Scoped Identifier**: A model identifier of the form `provider/model-id`. The provider segment is a short token identifying the routing gateway or vendor. Examples: `copilot/gpt-5`, `anthropic/claude-opus-4`.

**Glob Pattern**: A provider-scoped identifier containing one or more `*` wildcard characters. Used in alias list entries to match a family of concrete model names. Examples: `copilot/*sonnet*`, `openai/gpt-5*mini*`.

**Alias Name**: A bare identifier that resolves to an ordered list of candidate patterns or other alias names. Examples: `sonnet`, `large`, `auto`.

**Model Parameter**: A key=value pair encoded in the query string of a model identifier that supplies additional configuration to the model invocation. Example: `effort=high`.

**Alias Map**: The YAML map under the `models:` frontmatter key. Keys are alias names (or the empty string for the default policy). Values are ordered lists of model patterns or other alias names.

**Builtin Aliases**: The set of alias definitions shipped with AWF, covering the major model families across supported vendors.

**Default Policy** (`""`): The alias entry whose key is the empty string. When a workflow does not specify a model, the default policy governs which model family is selected.

**Resolution**: The process of converting a model identifier or alias name into a concrete, provider-scoped model name by following the fallback list and expanding aliases recursively.

---

## 4. Model Identifier Syntax

### 4.1 Grammar

A model identifier string MUST conform to the following ABNF grammar:

```
model-identifier  = base-identifier [ "?" query-string ]

base-identifier   = bare-name
                  / provider-scoped
                  / glob-pattern

bare-name         = 1*( ALPHA / DIGIT / "-" / "_" / "." )
                    ; MUST NOT start with "-" or "."

provider-scoped   = provider-token "/" model-token

provider-token    = ALPHA 0*( ALPHA / DIGIT / "-" )
                    ; starts with a letter; hyphens allowed but not at end

model-token       = model-segment *( "/" model-segment )
                    ; one or more nonempty slash-separated namespace segments;
                    ; the complete token is preserved for exact model IDs

model-segment     = model-char 0*( model-char / "." model-char )
                    ; segments separated by "."; each component starts with
                    ; ALPHA or DIGIT

model-char        = ALPHA / DIGIT / "-" / "_"
                    ; the underscore is permitted inside model tokens only

glob-pattern      = provider-token "/" model-glob-token

model-glob-token  = 1*( model-char / "." / "*" )
                    ; "*" is a wildcard that matches zero or more non-"/" characters

query-string      = param *( "&" param )

param             = param-key "=" param-value

param-key         = ALPHA 0*( ALPHA / DIGIT / "-" )
                    ; starts with a letter; no digits or hyphens at start

param-value       = 1*( ALPHA / DIGIT / "-" / "_" / "." )
```

**Allowed character set summary:**

| Segment | Allowed characters | Notes |
|---------|-------------------|-------|
| Provider token | `[A-Za-z0-9-]` | MUST start with a letter; MUST NOT end with `-` |
| Model token | `[A-Za-z0-9-_./]` | Contains one or more nonempty slash-separated segments; dot separates version components |
| Bare name | `[A-Za-z0-9-_.]` | MUST NOT start with `-` or `.` |
| Glob wildcard | `*` | Only in model-glob-token; provider token MUST NOT contain `*` |
| Parameter key | `[A-Za-z0-9-]` | MUST start with a letter |
| Parameter value | `[A-Za-z0-9-_.]` | |

Characters explicitly PROHIBITED in all segments: whitespace, `@`, `!`, `#`, `$`, `%`, `^`, `&` (except as separator), `(`, `)`, `+`, `=`, `[`, `]`, `{`, `}`, `|`, `\`, `:`, `;`, `,`, `<`, `>`, `/` (except as provider/model or exact model namespace separator), `?` (except as parameter separator), `"`, `'`.

**Notes:**

- The `?` character separates the base identifier from the query string.
- The first `/` separates the provider from the model token. Any remaining `/` characters are part of the exact model token and delimit nonempty namespace segments; for example, `openrouter/anthropic/claude-sonnet-4`. Glob tokens retain their separate grammar: `*` does not match `/`.
- An implementation MUST NOT percent-encode or percent-decode the model identifier string; the syntax is self-contained.
- Multiple parameters are separated by `&`.
- A bare identifier with no `?` and no `/` is treated as an alias name during resolution (see Section 8).

### 4.2 Examples

```text
# Bare alias name
sonnet

# Bare alias name with effort parameter
opus?effort=high

# Provider-scoped exact name
copilot/gpt-5

# Provider-scoped name with effort parameter
copilot/claude-opus-4.5?effort=medium

# Provider-scoped name with multiple parameters
openai/o3?effort=high&temperature=0.2

# Glob pattern (used in alias list entries only — not in engine.model)
copilot/*sonnet*
```

### 4.3 Parsing Rules

An implementation MUST parse a model identifier as follows:

1. Split on the first occurrence of `?`. The left side is the `base-identifier`; the right side (if present) is the `query-string`.
2. If the `base-identifier` contains `/`, it is a provider-scoped identifier or glob pattern. The segment before the first `/` is the provider token; the segment after is the model token.
3. If the `base-identifier` contains no `/`, it is a bare name. It MAY be an alias name or a concrete model name depending on context.
4. Parse the `query-string` as a sequence of `key=value` pairs separated by `&`.
5. Implementations MUST reject model identifiers where a parameter key or value contains characters outside the allowed set, with a compile-time validation error.

---

## 5. URL-Style Parameter Encoding

### 5.1 Motivation

Model invocation knobs such as reasoning effort, temperature, and top-p are provider-specific and frequently change as new models are released. Encoding them as query parameters on the model name keeps the alias map clean, avoids proliferating frontmatter keys, and makes parameters visible at the point of use.

### 5.2 Attachment Point

Parameters MUST be attached to the model identifier string. They apply to the model they are attached to after alias resolution terminates in a concrete provider-scoped name.

Parameters attached to an alias name MUST be forwarded to the first successfully resolved concrete model. A later section (Section 8.5) defines the forwarding semantics precisely.

### 5.3 Parameter Inheritance

When an alias list entry itself carries parameters (e.g., `opus?effort=high`), and the caller also specifies parameters (e.g., `sonnet?temperature=0.3`), the following precedence rules apply:

1. Parameters explicitly set on the **caller** identifier (the engine.model or alias list entry) take highest precedence.
2. Parameters inherited from a **resolved alias** fill in any key not set by the caller.
3. Parameters set in the **builtin alias** fill in any key not set by layers 1–2.

This allows callers to override specific parameters while inheriting the rest from the alias definition.

---

## 6. Defined Parameters

### 6.1 `effort`

Controls the reasoning depth or thinking budget for models that support extended reasoning (e.g., `claude-opus-4.*`, `o1`, `o3`, `o4` series).

| Value | Description |
|-------|-------------|
| `low` | Minimal reasoning tokens; fastest and least expensive |
| `medium` | Balanced reasoning budget (provider default where applicable) |
| `high` | Maximum reasoning tokens; highest quality, highest cost |

**Type**: enumerated string  
**Allowed values**: `low`, `medium`, `high`\
**Default**: provider-defined (typically `medium`)

Implementations MUST map these values to the provider's native reasoning-control API parameter. For Anthropic models this is the `thinking.budget_tokens` field; for OpenAI `o`-series models this is the `reasoning_effort` field. The exact mapping is engine-specific and outside the scope of this specification.

A Pi sub-agent automatic-selector request follows the AWF effort vocabulary: `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, or `max`, subject to Section 8.8 rule 5. For Pi versions 1.0 through 1.2, `max` MUST be excluded from the forwarded supported-effort set. The selected effort MUST be applied as the child's thinking level; both `none` and an omitted selected effort MUST explicitly disable child thinking rather than inherit a shared default. This automatic-selector path does not change ordinary alias parsing or validation.

A Codex sub-agent automatic-selector request uses the same seven AWF effort values. An explicit `?effort=` MUST constrain the selection. The generated role MUST set `model_reasoning_effort` to the selected value; the selector MUST exclude omitted-effort choices because omitting the role field can preserve the parent or spawn-default effort. An explicit `none` effort is distinct from an omitted effort.

An implementation MUST emit a compile-time warning when `effort` is set on a model known not to support extended reasoning.

**Examples:**

```yaml
# Workflow using opus with high effort
engine:
  id: copilot
  model: opus?effort=high

# Alias map entry with effort baked in
models:
  deep-think:
    - opus?effort=high
    - gpt-5?effort=high
```

### 6.2 `temperature`

Controls the sampling temperature for models that support it. Lower values produce more deterministic output; higher values produce more varied output.

| Value range | Description |
|-------------|-------------|
| `0.0`–`2.0` | Floating-point value (decimal notation, e.g. `0.7`) |

**Type**: decimal float string  
**Allowed values**: `0.0` through `2.0` inclusive  
**Default**: provider-defined

Implementations MUST convert the string to a floating-point number before forwarding to the provider API.

Implementations MUST emit a compile-time error if the value is outside the range `[0.0, 2.0]` or cannot be parsed as a decimal float.

**Examples:**

```yaml
engine:
  id: codex
  model: openai/gpt-5?temperature=0.2

models:
  deterministic:
    - gpt-5?temperature=0.0
    - sonnet?temperature=0.0
```

### 6.3 Future Parameters

This specification is designed to be extended. Future versions MAY define additional parameters. An implementation MUST silently ignore unrecognized parameter keys but SHOULD emit a warning to assist authors in identifying typos.

The following parameter names are reserved for future use and MUST NOT be used for other purposes:

- `top-p`
- `top-k`
- `max-tokens`
- `seed`
- `stop`

---

## 7. Alias Map Format

### 7.1 YAML Representation

The alias map is expressed under the `models:` key in workflow frontmatter:

```yaml
models:
  <alias-name>:
    - <model-pattern-or-alias>
    - <model-pattern-or-alias>
    ...
```

Each key is an alias name (a bare identifier). The special empty-string key (`""`) defines the **default policy** — the ordered list tried when no model is specified.

Each list entry is either:

- A **glob pattern** (provider-scoped, may contain `*`)
- A **provider-scoped model name** (no wildcards)
- Another **alias name** (bare identifier, resolved recursively)

Any of the above MAY carry URL-style parameters.

The keys `providers`, `default-ai-credits-pricing`, `allowed`, and `blocked` are reserved: they keep their own meaning under `models:` and are never alias names. Every other key is an alias name subject to V-MAF-005.

### 7.2 Example

```yaml
models:
  # Override the builtin sonnet alias to prefer a custom gateway
  sonnet:
    - mygateway/*sonnet-v3*
    - copilot/*sonnet*

  # New alias for high-effort reasoning tasks
  deep-think:
    - opus?effort=high
    - gpt-5?effort=high

  # Default policy: try deep-think first, fall back to sonnet
  "":
    - deep-think
    - sonnet
```

### 7.3 Constraints

- Alias names MUST match `bare-name` as defined in Section 4.1.
- Alias names MUST NOT contain `/`, `?`, or `&`.
- The same alias name MUST NOT appear more than once as a key within the same alias map layer. Duplicate keys are a compile-time error.
- Circular alias references (direct or transitive) are PROHIBITED and MUST be detected and reported as compile-time errors.
- An alias list MUST contain at least one entry.
- The alias name `router` is reserved (§9.4) and MUST NOT be defined. Alias entries MUST NOT be router values.

---

## 8. Fallback Resolution Algorithm

### 8.1 Overview

Resolution converts a model identifier (which may be an alias, a glob, or a concrete name) into a single **concrete provider-scoped model name** by following the fallback list until a match is found in the engine's model catalog.

### 8.2 Resolution Input

The resolution procedure takes:

- A **target**: the model identifier string from `engine.model`, or the alias name `""` if no model is specified.
- The **merged alias map**: the result of the three-layer merge described in Section 10.
- The **engine's model catalog**: the set of concrete model names available to the configured engine (provider-scoped, no wildcards).

### 8.3 Resolution Procedure

```
Resolve(target, aliasMap, catalog):
  1. Strip parameters from target → (base, params)
  2. If base is found as a key in aliasMap:
     a. Retrieve the ordered list L for base.
     b. For each entry E in L:
        i.  Strip parameters from E → (eBase, eParams)
        ii. Merge params ← MergeParams(params, eParams)   // caller wins
        iii.If eBase is a key in aliasMap → recurse: Resolve(eBase+MarshalParams(eParams), ...)
        iv. If eBase is a glob pattern → match against the automatically selectable catalog entries (§8.4.4); if any match, return first match + params
        v.  If eBase is a provider-scoped name (no wildcards) → if present in catalog, return eBase + params
     c. If no entry in L resolved → continue to next step (as if target were a bare name)
  3. If base matches catalog entry exactly → return base + params
  4. Resolution FAILS: stop before the engine starts, naming the unresolved alias/model (see Section 8.8).
```

### 8.4 Glob Matching

Glob patterns MUST be matched using the following rules:

- `*` matches zero or more characters that do not include `/`.
- Matching is case-insensitive.
- The provider prefix MUST be matched exactly (no wildcards in provider segment).

When multiple catalog entries match a glob pattern, the implementation MUST select the entry with the **highest semantic version** — it MUST NOT return the first lexicographic match. This ensures that alias-based resolution always resolves to the latest available model in a matched family.

#### 8.4.1 Semver Extraction

To rank matches, an implementation MUST extract the version string from a catalog entry using the following procedure:

1. Take the model-token portion (after the first `/`).
2. Scan right-to-left for the last occurrence of a version segment matching the pattern `\d+(\.\d+)*` (one or more dot-separated integers).
3. The extracted version string is used for comparison as a semver tuple.
4. If no version segment is found, the entry is treated as version `0.0.0` for ranking purposes.

Examples of version extraction:

| Catalog entry | Extracted version |
|---------------|------------------|
| `copilot/claude-opus-4.5` | `4.5` |
| `copilot/claude-opus-4` | `4` |
| `copilot/claude-sonnet-4.5-20250514` | `4.5` (scans to find last numeric sequence pattern; date portion treated separately — see §8.4.2) |
| `openai/gpt-5` | `5` |
| `copilot/gemini-2.5-pro` | `2.5` |
| `copilot/model-without-version` | `0.0.0` |

#### 8.4.2 Semver Comparison

Versions are compared as ordered tuples of non-negative integers. A shorter tuple is left-padded with zeros before comparison. Examples:

- `4.5` > `4` (i.e., `4.5` > `4.0`)
- `2.5` > `2.0`
- `5` > `4.5` (i.e., `5.0` > `4.5`)

When a model token contains a date suffix (e.g., `claude-sonnet-4.5-20250514`), the date is treated as a secondary sort key (higher date wins) only when the primary version tuples are equal.

When two entries have identical versions and identical date suffixes (or both lack dates), the implementation SHOULD preserve catalog ordering as a tiebreaker.

#### 8.4.3 Selection

```
SelectLatestMatch(pattern, catalog):
  matches = [ entry for entry in catalog if GlobMatch(pattern, entry) ]
  if matches is empty → return nil
  sort matches descending by (semver, date-suffix)
  return matches[0]
```

#### 8.4.4 Automatic Selection Eligibility

A glob match is a model the workflow did not name, so it MUST be limited to models the AWF API proxy allows to be chosen automatically. When an endpoint in the AWF `/reflect` response lists a model in its `routing_models` with `automatic_selection_eligible: false`, the implementation MUST treat that model as absent from the catalog when matching a glob pattern, and continue with the remaining matches or the next alias entry. AWF sets the field to `false` when the provider's own model list says the model cannot serve an agent turn: it is disabled in the model picker (`automatic_selection_reason: model_picker_disabled`), or its supported endpoints include none of Chat Completions, Responses, or Messages (`no_agent_endpoint`), as with an evaluation model that only serves `/v1/decisions`.

AWF owns this rule ([AWF configuration specification §12.8](https://github.com/github/gh-aw-firewall/blob/v0.29.17/docs/awf-config-spec.md#128-automatic-selection-is-restricted-to-models-that-can-serve-an-agent)), so implementations MUST read the field rather than recompute it from other catalog metadata. A model without the field remains eligible, so a `/reflect` response from an AWF version that does not publish it resolves as before. Exact matches are not affected: a configured exact model id (Section 8.8, rule 3) and an alias entry without `*` (Section 8.3, step 2.b.v), such as the built-in `evals` alias, resolve as written. When every glob match is ineligible and no later entry resolves, resolution fails with `model_unavailable` (Section 8.8, rule 6). Implementations SHOULD log the matches they skip.

### 8.5 Parameter Forwarding

When recursing into an alias, parameters accumulate using caller-wins semantics:

```
MergeParams(callerParams, aliasParams):
  result = aliasParams
  for each (key, value) in callerParams:
    result[key] = value   // caller overwrites alias
  return result
```

The resulting merged parameter set is attached to the resolved concrete model name.

### 8.6 Loop Detection

Circular alias references are strictly PROHIBITED. An implementation MUST detect and report cycles at both compile time and at runtime.

#### 8.6.1 Compile-Time Detection

When the alias map is built (after the three-layer merge described in Section 10), the implementation MUST perform a full cycle check over all alias keys before any resolution is attempted.

Algorithm: for each alias key, perform a depth-first traversal of its list entries. Maintain a set of alias names on the current DFS path. If any traversal reaches an alias key already on the current path, a cycle is detected and MUST be reported as a compile-time error that names every alias involved in the cycle.

Compilation MUST be aborted when a cycle is detected. A workflow with a cyclic alias map is invalid and MUST NOT produce a lock file.

**Example error:**

```
Error: circular alias reference detected: deep-think → opus → deep-think
  models:
    deep-think: [opus]
    opus: [deep-think]   ← cycle back to deep-think
```

#### 8.6.2 Runtime Detection

At runtime, an implementation MUST also guard against cycles that evade compile-time detection (e.g., when alias maps are constructed or extended dynamically, or when catalog entries alias-resolve at engine initialization).

The runtime resolver MUST maintain a per-resolution-call set of alias names visited on the current resolution path. If `Resolve` is invoked with an alias name already in the visited set, the implementation MUST:

1. Immediately abort the resolution of that model.
2. Log an error that includes the chain of aliases that led to the cycle.
3. Treat the failing model as unavailable (skip to the next fallback entry if one exists).
4. If no fallback remains, fail the workflow run with a descriptive error message.

The runtime guard is an additional safety net and does NOT replace compile-time detection.

### 8.7 Empty-String Default Policy

When `engine.model` is absent or empty, the implementation MUST use `""` (the empty string) as the target for resolution. An authored `models: { "": [...] }` entry (declared in either the main workflow frontmatter or an imported workflow) counts as an explicit model choice, MUST suppress implicit default model routing, and MUST bypass AWF `POST /select-model` automatic tier selection.

If the `""` key is not present in the merged alias map and no concrete runtime override pin is set (such as `GH_AW_MODEL_AGENT_*`, `GH_AW_DEFAULT_MODEL_*`, `COPILOT_PROVIDER_WIRE_MODEL`, a concrete CLI `-m` / `--model` / `-c model=` flag, or a top-level Codex `config.toml` `model`), a sandboxed built-in main-agent engine (`copilot`, `claude`, `codex`, or `pi`) running non-routed with `engine.model-catalog` enabled on AWF v0.29.22 or newer (where `/reflect` advertises `model_selector` `POST /select-model`) MUST invoke `POST /select-model` with the engine's static and runtime constraints and launch with the selected concrete model and reasoning effort. During the threat-detection phase, this requirement applies only when the effective detector model is an explicit or inherited, unshadowed `auto` value; an empty or omitted detector model retains the lightweight builtin `detection` default and MUST NOT invoke the selector solely because detection is running. When AWF is disabled, `/reflect` omits `model_selector`, `POST /select-model` returns `unsupported_provider`, `engine.model-catalog: false` is set, or the effective model is a concrete pin, the implementation MUST pass through to the engine's own model selection. An authored `models: { "": [...] }` entry continues to suppress implicit routing in every phase, including threat detection.

The empty-string policy applies to the main agent only. A child model omitted from a Claude, Codex, Copilot, or Pi sub-agent declaration inherits the resolved parent model and MUST NOT invoke `POST /select-model`. Claude's explicit `inherit` also MUST NOT invoke the selector.

### 8.8 Runtime Resolution and Provider-Prefixed Aliases

Resolution runs at runtime, in the engine harness, before the harness launches the engine CLI. The compiler validates the alias map (Section 11) and passes the merged map to the runtime; it does not choose a concrete model. Every engine harness that supports aliases (Copilot, Claude, Codex, Pi main and sub-agent models, and Agy) MUST run the same "resolve configured model" step (`resolveEngineModel` in `actions/setup/js/resolve_model_alias.cjs`) against the AWF `/reflect` catalogue, with these rules:

1. A configured model MAY carry a provider prefix (`copilot/opus`). When it does, the part after the prefix is looked up as the alias key, and only catalogue entries for that provider are considered. The harness's configured provider scopes an unprefixed alias in the same way.
2. An alias, and any glob inside its entries, resolves to the newest live match (Section 8.4), skipping models that are not automatically selectable (Section 8.4.4).
3. An exact model id MUST NOT be rewritten. A configured value whose id, after removing its provider prefix, exactly matches a live model id in that provider's `/reflect` catalogue is an exact id, even when an alias has the same name (for example `gpt-5-mini` or `gemini-3.8-flash`); the alias map is used only when there is no exact live match. Harnesses that check exact ids before launch fail with `model_unavailable` when the id is not listed, unless the main-agent harness can bind the unlisted pin unambiguously to a configured provider and wire API and AWF has active runtime recovery or an explicit `apiProxy.fallbackModels` chain for that provider; other harnesses pass it to the engine unchanged.
4. Parameters such as `?effort=` carry through as in Section 8.5.
5. For non-routed built-in main-agent runs (`copilot`, `claude`, `codex`, `pi`) with `AWF_REFLECT_ENABLED=1`, `engine.model-catalog` enabled, and `/reflect` advertising `POST /select-model`, an unshadowed `auto` spelling (`auto`, `copilot/auto`, `github-copilot/auto`, or `auto?effort=...`, when `models.auto` is not overridden by the workflow) MUST invoke `POST /select-model` and record `selection_source: "tier_fallback"` (with `effort` and `tier`) in `agent/model-resolution.json`; `no_eligible_candidate` is terminal and MUST NOT fall back to wildcard guessing. This selector behavior also applies during the threat-detection phase when the effective detector model is explicit or inherited, unshadowed `auto`; local selector diagnostics MUST identify `role=detection`, and the harness MUST NOT write the main-agent `agent/model-resolution.json` record. The role is not a field in the AWF selector request. An omitted detector model keeps the existing inheritance and default rules; an empty effective detector model does not itself trigger tier selection. Concrete detector pins, disabled catalogs, unsandboxed runs, older AWF pins without `model_selector`, and phases other than agent or detection MUST bypass the selector. An authored `models[""]` entry still suppresses automatic empty-model selection but does not shadow an explicit `auto`; workflow-defined `models.auto` retains its existing shadowing behavior. Pi's pre-AW-2a lock compatibility remains unchanged. If a selector call returns `unsupported_provider`, the harness uses its compatibility path. Outside the applicable selector path, `auto` keeps each engine's compatibility behavior (a Copilot gateway sentinel on Pi and Codex, Claude's own selection on Claude, or the newest advertised Claude Sonnet, Opus, or Haiku model when Claude uses the Copilot provider while skipping models marked `automatic_selection_eligible: false`).

   Automatic sub-agent selection across built-in engines (Claude, Codex, Copilot CLI, Copilot SDK, and Pi) MUST use one shared selection path (`selectSubagentModelFromAWF` over `selectModelFromAWF` in `actions/setup/js/awf_model_routing.cjs`). That shared path enforces the reserved child name `main`, the sandbox/catalogue/`model_selector` gate, `models.auto` shadowing, and provider-prefix scoping before calling AWF. The selector helper MUST validate every `selected` answer against its own request constraints before returning it: a valid wire model ID (1 to 128 characters matching `[A-Za-z0-9._/:@-]`), the requested provider, one of the requested `endpoints`, at least one requested `candidate_models` pattern when sent, the requested `effort_override` when set, a non-null effort when `allow_no_effort` is `false`, and membership in `supported_efforts` when non-null. Any out-of-constraint answer MUST be rejected with a `failed` `model.resolution` record carrying `selection_source: "tier_fallback"` and a consistent cause (`catalog_unavailable` for malformed responses or provider mismatches, `unsupported_endpoint` for disallowed endpoints, and `no_eligible_candidate` for candidate-model or effort mismatches). Each engine supplies only its request constraints and applies the selected model and effort to the child definition, publishing the `resolved` `model.resolution` record only after applying or staging succeeds.

   For a Claude inline sub-agent declaring unshadowed `auto`, including a same-provider prefix and optional `?effort=`, the harness MUST use the shared selection path restricted to the parent's configured provider, `/v1/messages`, and `claude-*` candidates.

   If `CLAUDE_CODE_EFFORT_LEVEL` is set in the final Claude launch environment, the selection MUST match that override, including omission for `auto` or `unset`. The Claude CLI flag `--effort` is a session default, not an override of a per-agent effort. Without the environment override, Claude Code 2.1.257+ MUST receive the selected effort in its generated agent definition when the selector returns a non-null effort. When the selector returns null, the generated definition MUST omit the effort field. For older Claude Code without an override, the harness MUST request `supported_efforts: []` with omission allowed. An explicit child's `?effort=` value MUST be honored or rejected with a diagnostic. The concrete model and applicable effort MUST be written to the generated workspace definition and the bare-mode plugin copy when used. Successful provenance MUST record the applied effort (or null for omission), tier, and `selection_source` under the child role in `usage/aw_session.jsonl`.

   When there is no environment override and the selected child has no effort of its own, a non-null CLI session default applies only if the child uses the same concrete model as the main agent. On Claude Code 2.1.257+, where the first request already offered all supported Claude efforts, an omitted-effort answer means that model supports none of them; the harness MUST fail directly with a failed `model.resolution` record (`no_eligible_candidate`) without making a second selector request. On older Claude Code, where the first request sent `supported_efforts: []`, the harness MUST confirm with AWF that the exact selected model admits the inherited effort before launch; the child definition omits the effort field and provenance records the inherited value.

   The Claude selector MUST NOT select or record a resolved model for a tracked repository agent declaring built-in `auto`; the harness warns that the file is unchanged. Shadowed `models.auto`, concrete models, `inherit`, omitted models, unsupported-provider responses, and catalogue-disabled, older-AWF, or unsandboxed runs retain their compatibility behavior.

   A Pi sub-agent MUST use automatic selection when all of the following are true:

   - the child explicitly declares an unshadowed `auto` selector as `auto`, `copilot/auto`, `github-copilot/auto`, or `auto?effort=...`;
   - the selector is within the parent's configured provider;
   - sandboxed AWF is enabled;
   - AWF is v0.29.22 or newer and `/reflect` advertises `model_selector` with `POST /select-model`;
   - `engine.model-catalog` is enabled; and
   - the child name is not `main`.

   The implementation MUST forward the Pi engine's supported endpoint constraints and supported effort constraints to AWF. A configured `engine.config.model.api` MUST narrow the endpoint constraint to that API. The supported-effort constraint MUST use the selector vocabulary in Section 6.1; for Pi 1.0 through 1.2 it MUST exclude `max`.

   AWF selection MUST resolve one concrete model, endpoint, and effort (which may be null). The implementation MUST apply the selected endpoint and thinking level to the child model metadata, using the selection as capability evidence when local metadata is absent. An effort of `none` or null MUST disable child thinking explicitly. The implementation MUST record selection provenance with `role` equal to the child name, the configured selector, the resolved model, the selected effort, the selected tier, and `selection_source`.

   A child with no model declaration MUST inherit the resolved parent model and MUST cause zero selector calls. Concrete child pins, shadowed `models.auto` aliases, catalogue-disabled runs, older-AWF or unsandboxed runs, unsupported-provider responses, and other compatibility paths MUST retain their existing behavior.

   If `POST /select-model` returns `no_eligible_candidate` or `catalog_unavailable`, or the selector request fails, the implementation MUST fail before child launch rather than silently wildcard-resolve the child. An `unsupported_provider` response MUST retain the established compatibility-resolution path.

   Pi shares one gateway entry per model ID. If an automatic child selection conflicts with the endpoint or effective reasoning settings of the main agent, a pinned, inherited, or alias-resolved child, or an earlier accepted automatic child, the implementation MUST ask AWF to select again from the same provider's advertised alternative model IDs. Each retry MUST retain the original selector constraints and AWF policy, exclude already rejected models, and remain bounded by the advertised candidates. The main agent, pins, and earlier accepted choices MUST NOT be reselected to resolve a conflict. The harness MUST record the accepted child choice, not a rejected attempt.

   If there is no compatible alternative or the conflict cannot be resolved by reselecting an automatic child, startup MUST fail with an actionable error identifying the conflicting model ID and incompatible settings. Missing capability metadata MUST NOT be treated as an explicit negative capability. The child name `main` is reserved and MUST NOT be used as a sub-agent name.

   Thinking compatibility MUST use each consumer's effective thinking level, including inherited child arguments, model-specific settings, and the shared default. An unused catalogue mapping MUST NOT reject otherwise compatible selections, and applying a selection MUST NOT change the wire effort of a pinned sibling through an inherited or clamped level.

   A workflow-declared Codex sub-agent with unshadowed `auto` MUST use `POST /select-model` when sandboxed with the catalogue enabled and AWF v0.29.22+ advertising the selector. Unprefixed `auto` or `auto?effort=...` uses the configured provider. A prefixed selector MUST match that provider: `openai/auto` is for OpenAI and `copilot/auto` is for GitHub Copilot. For example, `copilot/auto` on an OpenAI run MUST fail before making a selector request.

   The request MUST constrain the provider, endpoint to `/responses`, and supported efforts as in Section 6.1, and send `allow_no_effort: false`. Answer validation and failure recording follow the shared selector path above.

   Codex MUST set both `model` and `model_reasoning_effort` in the generated TOML role and record `selection_source: "tier_fallback"`, the selected tier, model, and applied effort under the child's role only after the generated roles are staged. Omitted models, `inherit`, concrete pins, workflow-defined `models.auto`, older AWF, unsandboxed and catalogue-disabled runs, and `unsupported_provider` responses retain existing behavior. Other selector failures MUST stop startup instead of falling back to alias guesses. The name `main` remains reserved.

   For a resumed durable SDK main agent, the current AWF selection takes precedence over model-specific settings, matching the SDK driver's effective-thinking resolver. This resume-specific precedence MUST NOT be applied to CLI or RPC main agents.

   A Copilot CLI sub-agent with an explicit unshadowed `auto` selector MUST use `POST /select-model` when sandboxed AWF v0.29.22+ advertises the endpoint and `engine.model-catalog` is enabled. The harness MUST resolve the main launch first and restrict child selection to the session's configured provider, active wire endpoint, and the main model's family when identifiable. An unknown family MUST NOT relax the provider or endpoint constraint.

   Copilot CLI cannot set a separate effort in the generated sub-agent definition. The selector MUST require the session effort when one is configured. With no configured effort, it MUST constrain selection to the CLI's actual default (`medium` for reasoning-capable models on the pinned CLI) or omission for an effort-free model. It MUST NOT select an effort and then discard it. A child that explicitly requests a different effort from the session fails model resolution. The `auto?effort=auto` selector requests no override; the native CLI flag `--reasoning-effort auto` is invalid.

   After applying the selected model to the CLI agent definition, the harness MUST record `model.resolution` under the child name with the concrete model, effective effort (possibly null), tier, and `selection_source: "tier_fallback"` in `usage/aw_session.jsonl`. A terminal selector error MUST NOT fall back to a wildcard. It prevents startup for a workflow-declared child; a repository child is warned and left unchanged. Inherited children, concrete pins, workflow-defined `models.auto`, disabled catalogues, older or disabled AWF, and unsupported-provider responses retain compatibility resolution.

   Both Copilot drivers MUST reject a workflow-declared sub-agent named `main` and warn and skip model resolution for a repository child named `main`, even if it has no model.

   A Copilot SDK sub-agent with an explicit unshadowed `auto` selector (including a configured `<provider>/auto` prefix and optional `?effort=...`) MUST use the shared selection path (`selectSubagentModelFromAWF`) when sandboxed AWF v0.29.22+ advertises `POST /select-model` and `engine.model-catalog` is enabled. Unlike CLI mode, Copilot SDK MUST allow mixed model families without restricting `candidate_models` to the main model's family, and MUST constrain `endpoints` to the routing endpoints backed by the SDK's registered `NamedProviderConfig` entries for that provider (for example, both `/responses` and `/chat/completions` when `copilot-responses` and `copilot-completions` are registered; only `/chat/completions` or only `/responses` for a single-wire-API native OpenAI registration; only `/v1/messages` for native Anthropic). A child MUST NOT be qualified onto an SDK provider whose bound wire API does not match the selected endpoint.

   The harness MUST bind the selected wire model to the matching SDK provider registration, ensure its `{ id, provider }` entry is present in the SDK's `inference.models` list without creating ambiguity for sibling pins, pass any non-null selected effort to the custom agent's `reasoningEffort` field in `agents.definitions`, and omit `reasoningEffort` when the selector returns `effort: null`. When the selector returns `effort: null` for the exact same qualified model as the main session while the main session sets a non-null `reasoningEffort`, the harness MUST reject the selection with a failed `model.resolution` record (`no_eligible_candidate`) rather than silently inheriting the session effort. After the SDK provider configuration and sub-agent environment contracts are bound and validated, the harness MUST publish `model.resolution` under the child's role in `usage/aw_session.jsonl` with `selection_source: "tier_fallback"`, the resolved wire model, applied effort (or null), and tier. Terminal selector errors MUST prevent startup for workflow-declared children and warn while falling back to the session model for repository children. Explicit pins, omitted or `inherited` models, reserved `main` checks, workflow-defined `models.auto`, `engine.model-catalog: false`, `unsupported_provider` responses, and older-AWF or unsandboxed runs retain compatibility behavior.

6. When an alias does not resolve, the step fails before the engine starts with cause `model_unavailable`. When the catalogue is incomplete (`models_fetch_complete` is not true, or the provider has no model list), the step refetches `/reflect` once; exact ids still pass through, and aliases fail with `catalog_unavailable`. A value that is both an alias name and a model id counts as an alias here, because the incomplete catalogue cannot show that the id is live.
7. When no catalogue can exist on the run (AWF is disabled with `sandbox.agent: false`, so `AWF_REFLECT_ENABLED` is not `1`), an id declared in an explicit workflow model overlay passes through unchanged. A version-shaped built-in alias key containing a hyphen followed by a digit also passes through when its unchanged built-in provider-scoped glob matches that key (for example `gpt-5-mini`, `gpt-5.5`, or `gpt-5`). This is native-engine pass-through, not proof of model availability. Pure aliases such as `small` or `opus`, and user-defined glob aliases, fail with `catalog_unavailable`; `auto` keeps rule 5. Rules 3 and 6 apply unchanged when AWF is enabled. No bundled pricing catalog is consulted.

The built-in aliases ship with the setup action (`model_aliases.json`, a copy of `pkg/workflow/data/model_aliases.json`). The compiler passes only the workflow-defined and imported aliases that differ from the built-ins to every harness in the `GH_AW_MODEL_ALIASES` step environment variable (`GH_AW_PI_MODEL_ALIASES` on Pi), with or without AWF, and omits the variable when the workflow defines and imports no aliases. The harness overlays the variable on the built-ins at run time, which reproduces the merged alias map, so the unsandboxed path resolves workflow-defined and imported aliases too.

The harness logs the configured and resolved model and writes a runner record to `agent/model-resolution.json`, projected into the unified session as `model.resolution`. Engines without the shared step (Gemini and declarative engines) receive the configured model unchanged, and the compiler warns when such an engine is given an alias.

For a non-routed Pi main launch selected by `POST /select-model`, the implementation **MUST** apply the selected effort as gateway-model capability evidence, even when the earlier `/reflect` snapshot or local Pi catalog is stale or lacks that capability. The selected effort takes precedence over `engine.config.model.reasoning`, which supplies capability metadata when AWF has not established it. The implementation **MUST** map effort `none` to Pi `off`. An omitted effort (`effort: null`) **MUST** disable reasoning and prevent Pi from supplying a default thinking level. Explicit thinking-level requests and configured `thinkingLevelMap` entries **MUST** retain their existing precedence.

The shared-entry compatibility rule also applies when only the Pi main agent uses the selector. The implementation **MUST** reject a main selection that would change the effective reasoning of an explicitly configured child sharing that entry. A child with no model declaration still inherits the main model without another selector request.

The informative [TLA+ discovery model and TLC configuration](https://github.com/github/gh-aw/tree/main/specs/model-alias)
cover one supported harness and one configured model, from compiler handoff through selection or failure.
The model checks exact-ID precedence, a single catalog refresh after failed alias resolution, preservation
of a first `model_unavailable` result if the refresh also fails, and that unresolved aliases do not launch
except for the native-engine pass-through above. It abstracts catalog responses as resolution outcomes rather
than modeling alias matching, engine-specific exact-ID validation, or best-effort runner records.

From the repository root, run with the pinned [TLC v1.7.4 release](https://github.com/tlaplus/tlaplus/releases/tag/v1.7.4):

```sh
java -cp "$TLA2TOOLS_JAR" tlc2.TLC \
  -config specs/model-alias/ModelAliasDiscovery.cfg specs/model-alias/ModelAliasDiscovery.tla
```

---

## 9. Builtin Aliases

AWF ships the following builtin aliases. Workflow frontmatter definitions (and imported workflow definitions) are merged on top of these; see Section 10 for merge precedence.

### 9.1 Vendor Family Aliases

| Alias | Patterns (in order) |
|-------|---------------------|
| `sonnet` | `copilot/*sonnet*`, `anthropic/*sonnet*` |
| `sonnet-6x` | `copilot/*sonnet-4.5*`, `copilot/*sonnet-4-5*`, `anthropic/*sonnet-4.5*`, `anthropic/*sonnet-4-5*`, `copilot/*sonnet-3.7*`, `copilot/*sonnet-3-7*`, `anthropic/*sonnet-3.7*`, `anthropic/*sonnet-3-7*`, `copilot/*sonnet-3.5*`, `copilot/*sonnet-3-5*`, `anthropic/*sonnet-3.5*`, `anthropic/*sonnet-3-5*` |
| `haiku` | `copilot/*haiku*`, `anthropic/*haiku*` |
| `opus` | `copilot/*opus*`, `anthropic/*opus*` |
| `gpt-4.1` | `copilot/gpt-4.1*`, `openai/gpt-4.1*` |
| `gpt-5` | `copilot/gpt-5*`, `openai/gpt-5*` |
| `gpt-5-mini` | `copilot/gpt-5*mini*`, `openai/gpt-5*mini*` |
| `gpt-5-nano` | `copilot/gpt-5*nano*`, `openai/gpt-5*nano*` |
| `gpt-5-codex` | `copilot/gpt-5*codex*`, `openai/gpt-5*codex*` |
| `reasoning` | `copilot/o1*`, `copilot/o3*`, `copilot/o4*`, `openai/o1*`, `openai/o3*`, `openai/o4*` |
| `gemini-flash` | `copilot/gemini-*flash*`, `google/gemini-*flash*` |
| `gemini-flash-lite` | `copilot/gemini-*flash*lite*`, `google/gemini-*flash*lite*`, `gemini/gemini-*flash*lite*` |
| `gemini-pro` | `copilot/gemini-*pro*`, `google/gemini-*pro*` |

### 9.2 Meta-Aliases

| Alias | Resolves to (in order) |
|-------|------------------------|
| `small` | `mini` |
| `mini` | `haiku`, `gpt-5-mini`, `gpt-5-nano`, `gemini-flash-lite` |
| `detection` | `small`, `copilot/gpt-*-luna`, `openai/gpt-*-luna`, `small-agent`, `agent` |
| `large` | `sonnet`, `gpt-5`, `gemini-pro` |
| `auto` | `copilot/auto`, `large` |
| `any` | `copilot/*`, `anthropic/*`, `openai/*`, `google/*`, `gemini/*` |
| `agent` | `sonnet-6x`, `gpt-5.4`, `gpt-5`, `gemini-pro`, `haiku`, `any` |
| `copilot` | `agent`, `gpt-5.4`, `sonnet`, `gpt-5`, `any` |
| `claude` | `agent`, `sonnet-6x`, `haiku`, `any` |
| `codex` | `agent`, `gpt-5-codex`, `gpt-5`, `any` |
| `gemini` | `agent`, `gemini-pro`, `gemini-flash`, `any` |

Meta-aliases reference other aliases and are resolved recursively. They allow workflow authors to express capability tiers (`mini`, `large`) without committing to a specific vendor.

`detection` is the builtin lightweight threat-detection default. It prefers small models, then Luna-tier models (`gpt-*-luna`), then `small-agent`, then `agent`, so threat detection selects an available model rather than failing when the catalog has no small model. The Luna patterns end at `luna`, so suffixed variants such as `gpt-5.6-luna-utility` do not match; when several Luna generations are available, the highest version wins (for example `gpt-6-luna` over `gpt-5.6-luna`). `mini` and `small` do not include Luna. This default alias is distinct from an explicit or inherited unshadowed `auto` detector model: only the latter is eligible for the detection-phase `POST /select-model` path defined in §8.7 and §8.8 rule 5.

### 9.3 Absence of Default Policy

The builtin alias set does NOT define a `""` entry. If a workflow does not define a `""` entry either, the engine's own default model is used.

### 9.4 Reserved Router Values

`router` and every identifier in the `router/` namespace (case-insensitive, with or without parameters) are reserved. They are not aliases and are never resolved through the alias map. The router values are:

| Value | Meaning |
|---|---|
| `router` | Model routing with `goal: cost` and `mode: auto` |
| `router/economy` | Model routing with `goal: cost` and `mode: economy` |
| `router/balanced` | Model routing with `goal: cost` and `mode: balanced` |
| `router/robust` | Model routing with `goal: cost` and `mode: robust` |

A router value is accepted only as the main agent's model (top-level `model`, `engine.model`, or an imported workflow's model). The compiler MUST normalize it into the equivalent `engine.model-routing` configuration and MUST NOT pass it to the engine as a model identifier. Implementations MUST reject:

- any other identifier in the reserved namespace (for example `router/fast` or `router/Economy`), listing the valid router values;
- router values with parameters, such as `router/economy?effort=high`;
- a `models:` alias named `router`, and router values in alias entries, `models.allowed`, `models.blocked`, `engine.model-routing.allowed-models`, or `engine.fallback-models`;
- router values for sub-agents, threat detection, evals, or other jobs;
- a router value combined with `engine.model-routing` or `engine.fallback-models`.

A literal router value MAY be combined with a single top-level `model-routing.allowed-models` shortlist in the workflow or a shared import. It MUST narrow only the main agent's router candidates, exactly as the equivalent nested shortlist does. It MUST NOT enable implicit routing, change a request policy, or be silently ignored when the effective model is fixed or expression-valued. The top-level block does not accept `goal` or `mode`.

Top-level `model-routing: false` in a workflow or shared import MUST disable implicit routing without selecting a model or changing model override precedence. It MUST NOT be combined with a literal router selector or a shortlist. `true` is not a selector. Compilers SHOULD warn on authored `engine.model-routing` declarations, including imports. For `goal: cost-speed` they MUST NOT substitute a cost objective or advertise an equivalent router selector.

AWF v0.29.17 and newer reject `cost-speed`. Compilers MUST diagnose this goal for those effective AWF versions while preserving support for older AWF pins.

A main-agent model that is a single expression, reading only contexts the activation job resolves as later jobs do, on a workflow eligible for routing MAY resolve to a router value at run time. The activation job MUST resolve it once, route the run at that level, and give later jobs the resolved value; any other reserved identifier MUST stop the run before the agent starts. A variable, or an expression on an ineligible workflow, that resolves to a router value at run time MUST stop the run before the agent starts. See [Model Routing](/gh-aw/reference/model-routing/).

---

## 10. Merge Precedence

### 10.1 Three-Layer Merge

The final alias map used for resolution is built from three layers, applied in order from lowest to highest priority:

| Priority | Layer | Rule |
|----------|-------|------|
| 1 (lowest) | Builtin aliases | Always present; shipped with AWF |
| 2 | Imported workflow aliases | First import to define a key wins among imports |
| 3 (highest) | Main workflow frontmatter `models:` | Always wins; overwrites any lower-layer entry for the same key |

### 10.2 Models Payload Merge Algorithm

The following pseudocode defines the exact merge procedure that produces the unified alias map from the three layers:

```
MergeAliasMap(builtins, importedMaps[], frontmatterMap):

  // Step 1: Start from builtins (layer 1 — always present, lowest priority)
  merged = copy(builtins)

  // Step 2: Apply imported maps in BFS order (layer 2 — overrides builtins; first-wins among imports)
  seenFromImports = set()
  for importedMap in importedMaps:         // BFS traversal order
    for key, list in importedMap:
      if key NOT IN seenFromImports:       // first import to define this key wins
        seenFromImports.add(key)
        merged[key] = copy(list)
      // if an earlier import already defined this key, ignore later imports

  // Step 3: Apply frontmatter map (layer 3 — always wins)
  for key, list in frontmatterMap:
    merged[key] = list                    // unconditionally overwrites any prior layer

  return merged
```

**Key properties of this algorithm:**

- The merge is performed at the **key level** — the entire list for a key is replaced, never merged entry-by-entry.
- Within the imported layer (step 2), imported keys override built-in aliases (for example, an imported `models.auto` overrides built-in `"auto"`), while using **first-wins** among peer imports: once a key is set by an earlier import, later imports defining the same key are silently ignored.
- The main workflow (step 3) uses **last-wins** relative to all other layers: it always overwrites.
- The algorithm runs **once at compile time** after all imports are resolved. The result is a stable, frozen map used for all subsequent resolution calls.

### 10.3 Key-Level Override

Override is performed at the **key level**: if an imported workflow or the main workflow defines `sonnet` or `auto`, its list replaces the entire builtin list (and a main workflow entry replaces any imported entry). There is no list-level merge.

### 10.4 Import Priority

When multiple imported workflows define the same alias key, the first import encountered in BFS traversal order wins. This is consistent with the `features:` merge semantics elsewhere in AWF.

### 10.5 Transitivity

When a resolved alias entry references another alias (e.g., `"" → sonnet`), the resolved `sonnet` is looked up in the **same merged map**. The merged map is computed once at compile time and remains stable throughout resolution.

---

## 11. Validation Rules

### 11.1 Syntax Validation

At compile time, an implementation MUST:

- **V-MAF-001**: Reject model identifiers that do not conform to the grammar in Section 4.1 with a parse error.
- **V-MAF-002**: Reject parameter values for `effort` that are not one of `low`, `medium`, `high`.
- **V-MAF-003**: Reject parameter values for `temperature` that cannot be parsed as a decimal float in `[0.0, 2.0]`.
- **V-MAF-004**: Reject glob patterns used in `engine.model` (glob patterns are valid only in alias list entries).
- **V-MAF-005**: Reject alias keys that contain `/`, `?`, or `&`.
- **V-MAF-006**: Reject any model identifier segment that contains a character outside the allowed set defined in Section 4.1. The implementation MUST name the offending character and the segment type (provider, model, alias, parameter key, or parameter value) in the error message.

The alias key and entry rules (V-MAF-001 to V-MAF-006, and V-MAF-011) apply equally to the main workflow's `models:` aliases and to each imported workflow's.

### 11.2 Semantic Validation

At compile time, an implementation MUST:

- **V-MAF-010**: Detect and report all circular alias references using the DFS algorithm described in Section 8.6.1. Compilation MUST be aborted on any detected cycle.
- **V-MAF-011**: Emit a warning for unrecognized parameter keys (after applying Section 6 known parameters).
- **V-MAF-012**: Emit a warning when `effort` is attached to a model known not to support extended reasoning.
- **V-MAF-014**: During `engine.fallback-models` validation, treat an unshadowed automatic primary (`auto`, `copilot/auto`, `github-copilot/auto`, with or without query parameters such as `?effort=...`) as belonging to the resolved backend without expanding it through built-in multi-provider chains (such as `large`), and reject any automatic retry entry (`auto` or `<provider>/auto`, with or without query parameters) independently of the built-in alias table.

At runtime, an implementation MUST:

- **V-MAF-013**: Guard against cycles not caught at compile time using the per-call visited-set guard described in Section 8.6.2. A runtime cycle MUST cause an immediate resolution failure with a descriptive error that includes the cycle chain.

### 11.3 Resolution Validation

At compile time, an implementation SHOULD:

- **V-MAF-020**: Warn when a model alias resolves to zero entries in the engine's catalog, indicating the alias may be misconfigured or the engine does not support those models.

---

## 12. Compliance Testing

### 12.1 Test Suite Requirements

#### 12.1.1 Syntax Tests

- **T-MAF-001**: Parse bare alias name `sonnet` → base=`sonnet`, params=`{}`
- **T-MAF-002**: Parse `opus?effort=high` → base=`opus`, params=`{effort: high}`
- **T-MAF-003**: Parse `copilot/gpt-5` → provider=`copilot`, model=`gpt-5`, params=`{}`
- **T-MAF-004**: Parse `openai/o3?effort=low&temperature=0.2` → provider=`openai`, model=`o3`, params=`{effort: low, temperature: 0.2}`
- **T-MAF-005**: Reject `copilot/*sonnet*` when used as `engine.model` (glob not allowed there)
- **T-MAF-006**: Reject `effort=extreme` (unknown effort value)
- **T-MAF-007**: Reject `temperature=3.0` (out of range)
- **T-MAF-008**: Reject `my model` (whitespace in identifier)
- **T-MAF-009**: Reject `my:model` (colon in identifier); error message MUST identify the offending character
- **T-MAF-010**: Parse namespaced exact model identifiers such as `openrouter/anthropic/claude-sonnet-4`, `openrouter/moonshotai/kimi-k3`, and `openrouter/vendor/team/model.v2`; preserve the complete model token and attached parameters.
- **T-MAF-011**: Reject namespaced identifiers containing an empty segment, invalid dot/dash placement, whitespace, prohibited punctuation, or percent-encoded separators.

#### 12.1.2 Resolution Tests

- **T-MAF-020**: `sonnet` resolves to first catalog match for `copilot/*sonnet*` or `anthropic/*sonnet*`
- **T-MAF-021**: In compatibility alias resolution (without AWF `POST /select-model`), `auto` resolves to `copilot/auto` for the Copilot API (passed as-is) and falls back through `large` → `sonnet` → concrete model for other providers; on sandboxed built-in main-agent runs with AWF v0.29.22+ `POST /select-model`, unshadowed `auto` and omitted models (without `models[""]`) delegate to `POST /select-model` (§8.7, §8.8 rule 5)
- **T-MAF-022**: `opus?effort=high` propagates `effort=high` to resolved concrete model
- **T-MAF-023**: Caller `opus?effort=high` + alias entry `opus?effort=medium` → resolved with `effort=high` (caller wins)
- **T-MAF-024**: Custom alias `deep-think: [opus?effort=high]` resolves via `opus` builtin alias
- **T-MAF-025**: Default policy `""` is used when `engine.model` is absent
- **T-MAF-026**: Given catalog `[copilot/claude-opus-4, copilot/claude-opus-4.5]` and pattern `copilot/*opus*`, resolution returns `copilot/claude-opus-4.5` (latest semver wins)
- **T-MAF-027**: Given catalog `[copilot/claude-sonnet-4.5-20250310, copilot/claude-sonnet-4.5-20250514]` and pattern `copilot/*sonnet*`, resolution returns `copilot/claude-sonnet-4.5-20250514` (latest date wins when versions are equal)
- **T-MAF-028**: Given catalog entries with no version string, they are ranked as `0.0.0` and lose to entries with a version
- **T-MAF-029**: Preserve and match the complete namespaced suffix during exact and glob resolution: `openrouter/anthropic/claude-sonnet-4` matches the identical catalog entry, does not match `openrouter/anthropic/claude-opus-4`, and `openrouter/*` does not match the namespaced entry.
- **T-MAF-050**: Given a Copilot catalog where `/reflect` marks `gpt-6-luna-decisions` and `gpt-5.6-luna-utility` with `automatic_selection_eligible: false`, `auto` and `gpt-5` resolve to `gpt-5.3-codex`, `gpt-6` fails with `model_unavailable`, and `evals` still resolves to `gpt-6-luna-decisions`. Without the field, resolution is unchanged.

#### 12.1.3 Merge Precedence Tests

- **T-MAF-030**: Main workflow `sonnet` key overwrites builtin `sonnet` key entirely
- **T-MAF-031**: First imported workflow to define `mini` wins over subsequent imports
- **T-MAF-032**: Main workflow always wins over imported workflow for the same key
- **T-MAF-033**: Key defined only in builtins and absent from all imports and frontmatter is preserved in merged map

- **T-MAF-060**: A sandboxed Pi sub-agent with unshadowed `auto`, `copilot/auto`, `github-copilot/auto`, or `auto?effort=...`, AWF v0.29.22+ advertising `model_selector`, and an enabled catalogue invokes `POST /select-model`; the request contains Pi endpoint and supported-effort constraints.
- **T-MAF-061**: Pi automatic-selector efforts accept `none`, `minimal`, `low`, `medium`, `high`, `xhigh`, and `max` for supported Pi versions; Pi 1.0 to 1.2 omits or rejects `max`. Ordinary alias parsing and validation remain unchanged.
- **T-MAF-062**: A successful Pi child selection applies the selected concrete endpoint and thinking level to child metadata and records provenance with `role` equal to the child name, configured selector, resolved model, effort, tier, and `selection_source`.
- **T-MAF-063**: A child with no model declaration inherits the resolved parent and produces zero `POST /select-model` calls.
- **T-MAF-064**: Shadowed `models.auto`, catalogue-disabled or older-AWF runs, unsandboxed execution, and concrete child pins make zero selector calls. An `unsupported_provider` selector response preserves compatibility resolution.
- **T-MAF-065**: `no_eligible_candidate`, `catalog_unavailable`, and request failures do not trigger wildcard guessing; the eligible selector path fails before child launch.
- **T-MAF-066**: Automatic Pi children sharing a model ID with the main agent or a pinned, alias-resolved, or automatic sibling retain compatible selections, including when initial capability metadata is absent. Incompatible automatic choices are retried through AWF with the original constraints and rejected model IDs excluded. A compatible alternative is used and recorded in the unified session; when no compatible alternative exists, the shared-entry conflict still prevents launch.
- **T-MAF-067**: A sub-agent named `main` is rejected.
- **T-MAF-068**: A non-routed Pi main launch applies selected `medium`, `xhigh`, `none`, and null efforts correctly, including endpoint selection, gateway settings, stale capability metadata, and unified-session selection provenance; `none` maps to `off`, null disables default thinking, and explicit Pi thinking overrides retain precedence. An incompatible child pin sharing the main gateway entry is rejected, while compatible pins and inherited choices continue to work.
- **T-MAF-069**: An eligible Codex `auto` child requests `/responses`, the configured provider and supported efforts, and excludes omitted-effort selections. An explicit child effort is enforced.
- **T-MAF-070**: Codex writes the selected model and effort to the child's TOML role and publishes the applied choice under that child's role. An invalid selection or role-staging failure produces no successful selection record.
- **T-MAF-071**: Codex inheritance, concrete child pins, reserved names, and compatibility paths do not invoke the selector. A mismatched provider prefix fails without a selector request. An `unsupported_provider` response retains compatibility resolution.

#### 12.1.4 Validation Tests

- **T-MAF-040**: Circular alias `a: [b]`, `b: [a]` is detected and reported as a compile-time error; compilation is aborted
- **T-MAF-041**: Longer cycle `a: [b]`, `b: [c]`, `c: [a]` is detected; error message names all three aliases
- **T-MAF-042**: Runtime cycle guard triggers when a dynamic alias expansion creates a cycle at engine startup; resolution falls back to next entry if available
- **T-MAF-043**: Unrecognized parameter key `?foo=bar` produces a compile-time warning
- **T-MAF-044**: Alias with no matching catalog entries produces a compile-time warning

#### 12.1.5 Copilot CLI Sub-Agent Tests

The Copilot harness regression suite (`actions/setup/js/copilot_harness.test.cjs`) exercises these runtime cases:

- **T-MAF-072**: Main selection precedes child selection. The request keeps the configured provider and active endpoint, including when the wire API is inferred or uses the CLI default. It adds a family constraint for a known main model and omits only that constraint for an unknown model.
- **T-MAF-073**: An explicit session effort excludes omission and other effort values. Without a flag, the CLI's default `medium` and omission for an effort-free child both remain eligible; `auto?effort=auto` requests no override. An invalid native effort flag prevents child selection.
- **T-MAF-074**: Only the automatic child receives a rewritten definition. Its applied model and effort are recorded under its role in the unified session. Omitted and inherited models make no selector calls.
- **T-MAF-075**: An incompatible selector result stops a workflow-declared child but leaves a repository child unchanged with a warning. `unsupported_provider` keeps legacy resolution.
- **T-MAF-076**: A workflow declaration named `main` fails, including without a model. A repository declaration named `main` produces a warning but no child resolution record in either Copilot driver.

#### 12.1.6 Claude Sub-Agent Tests

- **T-MAF-077**: Claude inline `auto` selects a Claude Messages model on the configured provider. A session-wide `medium` override governs the child even when per-agent effort is available.
- **T-MAF-078**: Without an override, Claude Code 2.1.257+ receives selected effort in the generated workspace and bare-mode copies, or has no effort field when AWF selects omission. Older versions request only omitted effort. When a child without its own effort lands on the main model under a CLI `--effort` default, Claude Code 2.1.257+ fails directly with a failed `model.resolution` record without a second request, while older versions confirm the exact model and effort with AWF. The unified session records the resulting effort under the child role, and an incompatible explicit effort fails before launch.
- **T-MAF-079**: A tracked Claude repository agent with built-in `auto` is left unchanged, warns, and makes no selector call or resolved-model record.
- **T-MAF-080**: Out-of-constraint selector answers (provider, endpoint, candidate model, effort override, disallowed omission, or unsupported effort) are rejected by the shared selector helper and produce matching failed `model.resolution` events in `usage/aw_session.jsonl` across Claude, Codex, Copilot CLI, Copilot SDK, and Pi.

#### 12.1.7 Copilot SDK Sub-Agent Tests

The Copilot harness and SDK session regression suites (`actions/setup/js/copilot_harness.test.cjs`, `actions/setup/js/copilot_sdk_session.test.cjs`, `actions/setup/js/engine_subagent_models.test.cjs`) exercise these runtime cases:

- **T-MAF-081**: Mixed model families and endpoints on GitHub Copilot SDK (`copilot-responses` and `copilot-completions`) bind the selected wire model to the matching SDK provider registration, populate `inference.models` and `agents.definitions`, and publish `model.resolution` under the child role in `usage/aw_session.jsonl` only after binding succeeds.
- **T-MAF-082**: Single-wire-API native OpenAI and native Anthropic SDK registrations narrow the selector request to the bound endpoint (for example, `/chat/completions` when `openai` binds `completions`), never send a Responses-only child down a Chat Completions binding, and verify the actual SDK `createSession` configuration (`inference.providers`, `inference.models`, `agents.definitions`).
- **T-MAF-083**: Selected per-agent effort is applied to `CustomAgentConfig.reasoningEffort` (or omitted for effort-free selections); an omitted-effort answer matching the main model while the main session sets a reasoning effort fails with `no_eligible_candidate`; explicit pins, omitted or `inherited` models, reserved `main`, shadowed `models.auto`, `engine.model-catalog: false`, `unsupported_provider`, and older-AWF or unsandboxed runs preserve existing behavior.

### 12.2 Compliance Checklist

| Requirement | Test ID | Level | Status |
|-------------|---------|-------|--------|
| Bare identifier parsing | T-MAF-001 | 1 | Required |
| Parameter parsing | T-MAF-002, 004 | 1 | Required |
| Glob rejection in engine.model | T-MAF-005 | 1 | Required |
| Invalid effort value rejection | T-MAF-006 | 1 | Required |
| Temperature range validation | T-MAF-007 | 1 | Required |
| Whitespace rejection (V-MAF-006) | T-MAF-008 | 1 | Required |
| Illegal character rejection with message | T-MAF-009 | 1 | Required |
| Namespaced exact-model parsing | T-MAF-010, 011 | 1 | Required |
| Full namespaced suffix preservation and matching | T-MAF-029 | 2 | Required |
| Single-hop alias resolution | T-MAF-020 | 2 | Required |
| Transitive alias resolution | T-MAF-021 | 2 | Required |
| Parameter propagation | T-MAF-022 | 2 | Required |
| Caller-wins parameter merge | T-MAF-023 | 2 | Required |
| Default policy (`""`) | T-MAF-025 | 2 | Required |
| Semver-aware glob selection (latest wins) | T-MAF-026 | 2 | Required |
| Date-suffix tiebreaker | T-MAF-027 | 2 | Required |
| Wildcards skip models that are not automatically selectable | T-MAF-050 | 2 | Required |
| Main workflow wins merge | T-MAF-030 | 2 | Required |
| Compile-time circular alias detection | T-MAF-040, 041 | 3 | Required |
| Runtime circular alias guard | T-MAF-042 | 3 | Required |
| Unrecognized param warning | T-MAF-043 | 3 | Recommended |
| Empty catalog warning | T-MAF-044 | 3 | Recommended |
| Pi sub-agent selector gating and request constraints | T-MAF-060, 061 | 2 | Required |
| Pi selector application and provenance role | T-MAF-062 | 2 | Required |
| Parent inheritance with zero selector calls | T-MAF-063 | 2 | Required |
| Compatibility-path gating | T-MAF-064 | 2 | Required |
| Selector error and fallback behavior | T-MAF-065 | 2 | Required |
| Shared-model endpoint/reasoning conflict | T-MAF-066 | 2 | Required |
| Reserved sub-agent name | T-MAF-067 | 1 | Required |
| Pi main-launch selector effort and capability application | T-MAF-068 | 2 | Required |
| Codex sub-agent selector and applied provenance | T-MAF-069, 070, 071 | 2 | Required |
| Copilot CLI session provider, endpoint, and family | T-MAF-072 | 2 | Required |
| Copilot CLI effective effort and omission | T-MAF-073 | 2 | Required |
| Copilot CLI child definition, provenance, and inheritance | T-MAF-074 | 2 | Required |
| Copilot CLI selector failure and compatibility handling | T-MAF-075 | 2 | Required |
| Reserved `main` role in both Copilot drivers | T-MAF-076 | 1 | Required |
| Claude provider, endpoint, and session effort constraints | T-MAF-077 | 2 | Required |
| Claude effort compatibility, generated definitions, and provenance | T-MAF-078 | 2 | Required |
| Tracked Claude repository agent with `auto` | T-MAF-079 | 2 | Required |
| Shared sub-agent selection validation and failure-record parity | T-MAF-080 | 2 | Required |
| Copilot SDK mixed-family child binding and provenance | T-MAF-081 | 2 | Required |
| Copilot SDK single-binding provider endpoint narrowing | T-MAF-082 | 2 | Required |
| Copilot SDK child reasoningEffort application and compatibility paths | T-MAF-083 | 2 | Required |

---

## 13. Safeguards

This section defines normative safeguards that conforming implementations MUST apply to protect against malformed inputs, configuration errors, and resource exhaustion in model alias handling.

### 13.1 Alias Chain Depth Limit

**R-MAF-S001**: Implementations MUST enforce a maximum alias chain resolution depth. The default maximum chain depth is **10** hops. If recursive resolution exceeds this depth, the implementation MUST abort resolution with error code **V-MAF-008** and a descriptive error message that names the alias key that triggered the depth limit and the configured depth ceiling. Implementations MUST NOT silently return an empty candidate list.

Error message format (informative):
```
model alias chain exceeded maximum depth (10): resolution path reached '{{alias-key}}' after 10 hops
```

Test coverage for this requirement is provided by test case **T-MAF-055** in `pkg/workflow/model_alias_validation_test.go`, which constructs a synthetic alias map of depth 11 and asserts that resolution fails with a V-MAF-008 error that identifies the terminal alias key.

This limit prevents runaway resolution in pathological alias maps and bounds the worst-case cost of compile-time alias expansion.

### 13.2 UTF-8 Validity of Model Name Strings

**R-MAF-S002**: All model identifier strings — including alias keys, provider names, model names, parameter keys, and parameter values — MUST be valid UTF-8 byte sequences. Implementations MUST reject any identifier that contains ill-formed UTF-8 bytes with a parse error that identifies the invalid byte position.

**R-MAF-S003**: Even when a string is valid UTF-8, implementations MUST further restrict the allowed code points to the character set defined in Section 4.1. Valid UTF-8 characters outside that allowed set (for example, Unicode letters or non-ASCII punctuation) MUST be rejected as a V-MAF-006 violation, naming the offending code point in the error message.

### 13.3 Out-of-Range `effort` and `temperature` Handling

**R-MAF-S004**: Implementations MUST reject `effort` values that are not one of the literals `low`, `medium`, or `high` (case-sensitive). The rejection MUST occur at compile time (V-MAF-002) with an error message that identifies the offending value and the set of valid values.

**R-MAF-S005**: Implementations MUST reject `temperature` values that cannot be parsed as a decimal float in the closed interval `[0.0, 2.0]`. The rejection MUST occur at compile time (V-MAF-003) with an error message that identifies the offending value and the valid range. Values that parse as a float but fall outside `[0.0, 2.0]` are a range error distinct from non-numeric values; both MUST produce a rejection.

### 13.4 Corrupt or Malformed Builtin Alias Map

**R-MAF-S006**: The builtin alias map shipped with AWF MUST be validated at process startup before any resolution request is processed. If the builtin map fails validation (for example, due to a corrupt embed, schema mismatch, or presence of a cycle), the implementation MUST fail with a fatal startup error rather than silently continuing with a partial or empty builtin map.

**R-MAF-S007**: If the builtin alias map cannot be loaded (for example, due to a missing embed or an unexpected format change), implementations MUST surface a clear error that distinguishes builtin-map corruption from user configuration errors. The error MUST NOT be masked as a "model not found" resolution failure.

---

## 14. Sync Notes

This section maps normative sections of this specification to the implementation files in `pkg/workflow/` that realize each requirement. Use this mapping to identify which files must be reviewed or updated when specification sections change.

**Last verified**: 2026-07-08

### §4–§6 Parsing and Parameter Encoding

| Spec Section | Description | Implementation File(s) |
|---|---|---|
| §4 Model Identifier Syntax | Grammar for bare names, provider-scoped names, namespaced exact model tokens, glob patterns, parameter encoding | `pkg/workflow/model_identifier.go` (`ParseModelIdentifier`, `validateModelToken`); `actions/setup/js/resolve_model_alias.cjs` (`globMatch`) |
| §5 URL-Style Parameter Encoding | `?key=value` parsing, percent-decoding, duplicate key handling | `pkg/workflow/model_aliases.go` (`parseModelIdentifier`) |
| §6 Defined Parameters | `effort` and `temperature` normalization and validation | `pkg/workflow/model_alias_validation.go` (V-MAF-002, V-MAF-003) |

### Namespaced Syntax Test Reference (§4.1 / V-MAF-001 / V-MAF-006)

- **T-MAF-010/T-MAF-011**: `pkg/workflow/model_alias_validation_test.go`, `TestParseModelIdentifier_NamespacedModel` — covers valid namespaced identifiers and invalid empty, malformed, whitespace-containing, prohibited-character, and percent-encoded forms.
- **T-MAF-029**: `actions/setup/js/resolve_model_alias.test.cjs`, `preserves the full namespaced model token when matching` — verifies complete-suffix preservation and matching behavior.
- **T-MAF-050**: `actions/setup/js/resolve_model_alias.test.cjs`, `alias wildcards and automatic selection eligibility`, and `actions/setup/js/model_fallback.test.cjs`, `skips Claude models AWF marks as not automatically selectable`. Eligibility is applied by `filterAutomaticallySelectable` in `actions/setup/js/resolve_model_alias.cjs`.

### §7–§10 Alias Map and Resolution

| Spec Section | Description | Implementation File(s) |
|---|---|---|
| §7 Alias Map Format | YAML `models:` key parsing; alias list ingestion; reserved keys | `pkg/workflow/model_aliases.go` (`extractMainModelAliases`), `pkg/parser/schemas/main_workflow_schema.json` |
| §8 Fallback Resolution Algorithm | Recursive resolution, parameter merge, glob matching, semver ranking, cycle guard | `pkg/workflow/model_aliases.go` (`resolveModel`, `scatterSchedule`), `pkg/workflow/model_alias_validation.go` |
| §8.6 Loop Detection | Compile-time DFS cycle detection (§8.6.1) and runtime visited-set guard (§8.6.2) | `pkg/workflow/model_alias_validation.go` (`detectCircularModelAliases`, `dfsCycleCheck`) |
| §9 Builtin Aliases | Builtin alias map definition and embed | `pkg/workflow/model_aliases.go` (builtin alias initialization) |
| §10 Merge Precedence | Three-layer merge algorithm (builtins → imports → main) | `pkg/workflow/model_aliases.go` (`mergeImportedModelAliases`), `pkg/workflow/model_aliases_import_test.go` |

### §11 Validation Rules

| Spec Section | Description | Implementation File(s) |
|---|---|---|
| §11.1 Syntax Validation | V-MAF-001 through V-MAF-006 compile-time checks | `pkg/workflow/model_alias_validation.go`, `pkg/workflow/model_aliases.go` |
| §11.2 Semantic Validation | V-MAF-010 cycle detection, V-MAF-011 unknown param warning, V-MAF-012 effort warning | `pkg/workflow/model_alias_validation.go` |
| §11.3 Resolution Validation | V-MAF-020 alias with no live match. There is no compile-time catalogue check: the shared runtime step fails with `model_unavailable` (or `catalog_unavailable` when discovery is incomplete), and the compiler warns when an engine without that step is given an alias | `actions/setup/js/resolve_model_alias.cjs` (`resolveEngineModel`), `pkg/workflow/configured_model_validation.go` (`warnEngineCannotResolveModelAlias`) |

### §8.8 Pi main-launch selector application

| Spec Section | Description | Implementation File(s) |
|---|---|---|
| §8.8 Pi main-launch selector application | Selected effort capability evidence, `none` to `off`, null-effort reasoning disablement, and thinking-override precedence | `actions/setup/js/pi_models_json.cjs`; `actions/setup/js/pi_models_json.test.cjs` |

### Loop Detection Test Reference (§8.6 / V-MAF-010)

The compile-time loop-detection safeguard (§8.6.1 / V-MAF-010) is tested in:

- **File**: `pkg/workflow/model_alias_validation_test.go`
- **Direct-cycle test** (T-MAF-040): `TestParseModelIdentifier_T_MAF_040` — validates that a two-node cycle `a → b → a` is detected and reported as a compile-time error.
- **Three-node cycle test** (T-MAF-041): `TestParseModelIdentifier_T_MAF_041` — validates that a three-node cycle `a → b → c → a` is detected and all three alias names appear in the error message.
- **Frontmatter integration**: cycle detection through the full frontmatter merge path is covered by a test that asserts V-MAF-010 fires on cyclic frontmatter `models:` entries.

---

## 15. Norms

The key words **MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **NOT RECOMMENDED**, **MAY**, and **OPTIONAL** in the requirement column of this section are to be interpreted as described in [RFC 2119](https://www.rfc-editor.org/rfc/rfc2119) and [RFC 8174](https://www.rfc-editor.org/rfc/rfc8174).

This section provides a normative reference table for all MUST/SHALL requirements defined in §§4–13 of this specification. The table covers both validation rule identifiers (`V-MAF-*`, defined in §11) and safeguard identifiers (`R-MAF-S*`, defined in §13). Use this section as a quick-reference index for verifying implementation compliance or mapping a requirement to its definitive section.

### 15.1 Validation Rule Norms (§11)

| ID | Section | Normative Requirement |
|---|---|---|
| V-MAF-001 | §11.1 | MUST reject model identifiers that do not conform to the §4.1 grammar |
| V-MAF-002 | §11.1 | MUST reject `effort` values not in `{low, medium, high}` |
| V-MAF-003 | §11.1 | MUST reject `temperature` values not parseable as float in `[0.0, 2.0]` |
| V-MAF-004 | §11.1 | MUST reject glob patterns used as `engine.model` |
| V-MAF-005 | §11.1 | MUST reject alias keys containing `/`, `?`, or `&` |
| V-MAF-006 | §11.1 | MUST reject identifiers with characters outside the §4.1 allowed set; MUST name the offending character and segment type in the error |
| V-MAF-010 | §11.2 | MUST detect and report all circular alias references at compile time using DFS; MUST abort compilation on any cycle |
| V-MAF-011 | §11.2 | MUST emit a warning for unrecognized parameter keys |
| V-MAF-012 | §11.2 | MUST emit a warning when `effort` is attached to a model known not to support extended reasoning |
| V-MAF-013 | §11.2 | MUST guard against runtime cycles using a per-call visited set; a runtime cycle MUST cause an immediate resolution failure with a descriptive error naming the cycle chain |
| V-MAF-020 | §11.3 | SHOULD warn when a model alias resolves to zero entries in the engine catalog |

### 15.2 Safeguard Norms (§13)

| ID | Section | Normative Requirement |
|---|---|---|
| R-MAF-S001 | §13.1 | MUST enforce a maximum alias chain resolution depth of 10 hops; MUST abort with error code V-MAF-008 and a descriptive error naming the terminal alias key and depth ceiling on overflow |
| R-MAF-S002 | §13.2 | MUST reject model identifier strings containing ill-formed UTF-8 bytes |
| R-MAF-S003 | §13.2 | MUST reject valid-UTF-8 characters outside the §4.1 allowed code-point set as a V-MAF-006 violation |
| R-MAF-S004 | §13.3 | MUST reject `effort` values not in `{low, medium, high}` at compile time with a message identifying the offending value |
| R-MAF-S005 | §13.3 | MUST reject `temperature` values outside `[0.0, 2.0]` at compile time, distinguishing non-numeric values from out-of-range floats |
| R-MAF-S006 | §13.4 | MUST validate the builtin alias map at process startup; MUST fail fatally if the builtin map is corrupt or contains a cycle |
| R-MAF-S007 | §13.4 | MUST surface a clear error distinguishing builtin-map load failure from user configuration errors |

---

## 16. Operations

This section defines the caller-facing lifecycle for resolving a model alias at run time, before the engine starts (Section 8.8).

1. **Invoke Resolution**: The implementation MUST parse the caller-provided model identifier into base identifier and parameter map before attempting alias expansion.
2. **Initialize Guards**: The implementation MUST initialize a depth counter (starting at 0) and a per-call visited-set before traversing alias references.
3. **Resolve Recursively**: For each alias hop, the implementation MUST increment depth, merge parameters per §8.3, and reject cycles when the current alias key already exists in the visited-set (before adding it for this hop).
4. **Enforce Limits**: The implementation MUST fail with a resolution error when depth exceeds the safeguard ceiling defined by R-MAF-S001.
5. **Return Deterministically**: The implementation MUST return the first conforming concrete model selected by §8 ordering rules, or a descriptive error when no candidate can be resolved.

---

## Appendices

### Appendix A: Complete Resolution Example

#### A.1 Scenario

A workflow specifies:

```yaml
engine:
  id: copilot
  model: deep-think?temperature=0.1

models:
  deep-think:
    - opus?effort=high
    - gpt-5?effort=high
```

The Copilot catalog contains: `copilot/claude-opus-4.5`, `copilot/gpt-5`.

#### A.2 Resolution Trace

```
Resolve("deep-think?temperature=0.1", mergedMap, catalog)
  base = "deep-think", params = {temperature: 0.1}
  "deep-think" found in map → list: ["opus?effort=high", "gpt-5?effort=high"]

  Entry 1: "opus?effort=high"
    eBase = "opus", eParams = {effort: high}
    MergeParams({temperature: 0.1}, {effort: high})
      → {effort: high, temperature: 0.1}   // both keys, no conflict
    "opus" found in map → list: ["copilot/*opus*", "anthropic/*opus*"]

    Entry 1.1: "copilot/*opus*"
      Glob match against catalog:
        copilot/claude-opus-4.5 matches copilot/*opus*  ✓
      Return "copilot/claude-opus-4.5?effort=high&temperature=0.1"
```

#### A.3 Result

The engine is invoked with model `copilot/claude-opus-4.5` and parameters:
- `effort = high`
- `temperature = 0.1`

### Appendix B: Schema Reference

The `models:` field in AWF frontmatter is defined in the main workflow JSON Schema (`pkg/parser/schemas/main_workflow_schema.json`) as follows (informative excerpt):

```json
{
  "models": {
    "type": "object",
    "description": "Named model alias definitions with ordered fallback lists...",
    "additionalProperties": {
      "type": "array",
      "items": {
        "type": "string",
        "description": "A vendor/modelid glob pattern or alias name"
      }
    }
  }
}
```

The `engine.model` field is defined as:

```json
{
  "model": {
    "type": "string",
    "description": "Optional specific LLM model to use (e.g., 'claude-3-5-sonnet-20241022', 'gpt-4')."
  }
}
```

This specification extends both fields by normalizing the string format they accept.

### Appendix C: Extending with New Parameters

To propose a new model parameter for inclusion in Section 6:

1. The parameter key MUST be a valid `param-key` per the grammar in Section 4.1.
2. The parameter MUST have a clearly defined value set or range.
3. The parameter MUST map to a concrete provider API field for at least one supported engine.
4. The parameter name MUST NOT conflict with any reserved name listed in Section 6.3.

Until a parameter is formally added to this specification, workflow authors MAY use custom parameters with the understanding that AWF will emit a warning and forward the value as-is to the engine.

### Appendix D: Security Considerations

Model parameters are compile-time configuration values and are not derived from untrusted user input during workflow execution. However, implementations MUST:

- Reject parameter values that fall outside their defined range to prevent unexpected provider API behavior.
- Not expose parameter values in public logs, as they may reveal information about the reasoning strategy or cost envelope of a workflow.
- Treat model names and parameters as configuration (not executable) to avoid injection into shell commands.

---

## References

### Normative References

- **[RFC 2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997. <https://www.ietf.org/rfc/rfc2119.txt>
- **[RFC 3986]** Berners-Lee, T. et al., "Uniform Resource Identifier (URI): Generic Syntax", RFC 3986, January 2005. <https://www.ietf.org/rfc/rfc3986.txt>
- **[AWF-SCHEMA]** GitHub Agentic Workflows Main Workflow JSON Schema. `pkg/parser/schemas/main_workflow_schema.json`

### Informative References

- **[AWF-ENGINES]** GitHub Agentic Workflows — AI Engines reference. <https://gh-aw.pages.dev/reference/engines/>
- **[AWF-AIC-SPEC]** GitHub Agentic Workflows — AI Credits Specification. <https://gh-aw.pages.dev/specs/ai-credits-specification/>
- **[ANTHROPIC-THINKING]** Anthropic — Extended Thinking documentation. <https://docs.anthropic.com/en/docs/build-with-claude/extended-thinking>
- **[OPENAI-REASONING]** OpenAI — Reasoning models guide. <https://platform.openai.com/docs/guides/reasoning>

---

## Change Log

### Version 1.17.0 (Draft)

- **Added**: §8.8 rule 5 and §12.1.7 (T-MAF-081 through T-MAF-083) extend the shared automatic sub-agent selection path (`selectSubagentModelFromAWF`) to Copilot SDK sub-agents with mixed-family support, SDK provider-registration endpoint narrowing and model binding, per-agent `CustomAgentConfig.reasoningEffort` application, and post-binding `usage/aw_session.jsonl` provenance.

### Version 1.16.0 (Draft)

- **Changed**: §8.8 rule 5 consolidates automatic sub-agent selection and selector answer validation (provider, endpoints, `candidate_models`, `effort_override`, `allow_no_effort`, `supported_efforts`, and wire model ID) into one shared path (`selectSubagentModelFromAWF` over `selectModelFromAWF`) with consistent deferred `resolved` and `failed` `model.resolution` provenance across Claude, Codex, Copilot CLI, and Pi (T-MAF-080).
- **Changed**: §8.8 rule 5 and T-MAF-078 settle the Claude CLI `--effort` case when an automatic child lands on the main model without its own effort: Claude Code 2.1.257+ fails directly without a second selector request, while older versions that requested `supported_efforts: []` retain the AWF confirmation check.

### Version 1.15.0 (Draft)

- **Added**: §8.7 and §8.8 rule 5 define gated Claude inline sub-agent `auto` selection, including provider, endpoint, effort precedence, and version compatibility. Selected models and applicable effort are applied to generated definitions and recorded under the child role. Tracked repository agents remain unchanged.
- **Changed**: §8.8 rule 5 and T-MAF-066 cover bounded AWF reselection when a Pi automatic child conflicts with a shared gateway entry. Only the accepted choice is recorded; startup still fails if there is no compatible alternative.

### Version 1.14.0 (Draft)

- **Added**: §8.7 and §8.8 rule 5 define Copilot CLI automatic child selection within the main session's provider, endpoint, model family when known, and effective effort. Successful choices are applied to the child definition and recorded under the child's role.
- **Added**: §8.8 reserves the Copilot child name `main` in both drivers. §12 maps the new contract to harness regression tests, including inheritance and compatibility behavior.

### Version 1.13.0 (Draft)

- **Added**: §6.1 and §8.8 rule 5 define gated automatic tier selection for workflow-declared Codex sub-agents, including provider, endpoint, supported-effort, explicit-effort, generated-role, provenance, inheritance, and compatibility-path requirements.
- **Added**: Conformance tests T-MAF-069 through T-MAF-071 and the corresponding compliance checklist entry for Codex sub-agent automatic selection and applied provenance.

### Version 1.12.0 (Draft)

- **Added**: §8.8 specifies Pi main-launch application of the selected `POST /select-model` effort as gateway capability evidence, including stale `/reflect` or local-catalog handling, `none` to `off`, null-effort reasoning disablement, and precedence for explicit Pi thinking overrides.

### Version 1.11.0 (Draft)

- **Added**: §6.1 and §8.8 rule 5 define gated automatic model selection for explicit Pi sub-agent `auto` selectors through AWF v0.29.22+ `POST /select-model`, including endpoint and effort constraints, Pi 1.0–1.2 `max` exclusion, selected child metadata, and selection provenance.
- **Added**: §8.7 and §8.8 rule 5 require omitted Pi child models to inherit the parent with zero selector calls, reserve the child name `main`, and reject incompatible endpoint or reasoning settings for a shared Pi model ID.
- **Clarified**: Automatic-selector requests use AWF's effort vocabulary without changing ordinary alias parsing or validation; unsupported-provider responses retain compatibility resolution.

### Version 1.10.0 (Draft)

- **Changed**: §8.7 and §8.8 rule 5 now define the detection-phase selector boundary: explicit or inherited unshadowed `auto` invokes `POST /select-model`, with local diagnostics identifying `role=detection`. Existing detector inheritance and lightweight defaults are preserved; an empty effective detector model does not itself trigger tier selection.
- **Clarified**: §9.2 distinguishes the builtin `detection` default from explicit or inherited detector `auto`, while preserving authored `models[""]` suppression, concrete pins, catalog-disabled behavior, provider scoping, and compatibility pass-through paths.

### Version 1.9.0 (Draft)

- **Changed**: §8.7, §8.8 (rules 3 and 5), and T-MAF-021 updated for AWF v0.29.22+ `POST /select-model`: sandboxed built-in main-agent runs (`copilot`, `claude`, `codex`, `pi`) with `engine.model-catalog` enabled delegate omitted models (without `models[""]`) and unshadowed `auto` to `POST /select-model`, keeping engine-native passthrough for compatibility paths (`sandbox.agent: false`, older AWF pins, pre-AW-2a locks, `engine.model-catalog: false`, `unsupported_provider`, and non-main-agent roles); unambiguous unlisted concrete pins hand off to AWF recovery or `apiProxy.fallbackModels` when active for that provider.

### Version 1.8.0 (Draft)

- **Fixed**: §10.2–§10.3 merge precedence pseudocode and prose now match §10.1: imported aliases override built-in aliases (including imported `models.auto`) while preserving first-import-wins among peer imports and main-workflow precedence.
- **Added**: §8.7 specifies that an authored `models: { "": [...] }` default alias (in main frontmatter or imports) counts as an explicit model choice and suppresses implicit default model routing.
- **Added**: §11.2 (V-MAF-014) specifies `engine.fallback-models` validation for unshadowed automatic primaries and explicit rejection of automatic retry entries (including provider-qualified `auto`) independently of the built-in alias table.

### Version 1.7.0 (Draft)

- **Added**: §8.4.4 alias wildcards, and Claude's `auto` on the Copilot provider, skip models that AWF's `/reflect` marks `automatic_selection_eligible: false`. Exact model ids and alias entries without `*` are unaffected, and a catalog without the field resolves as before. Conformance test T-MAF-050.
- **Fixed**: The Abstract and §16 said alias resolution selects a model at compile time; it runs at run time, before the engine starts (§8.8).

### Version 1.6.0 (Draft)

- **Added**: §9.4 supports a top-level routing opt-out. The nested syntax and `cost-speed` are deprecated but remain supported during migration.

### Version 1.5.0 (Draft)

- **Added**: §9.4 allows one top-level `model-routing.allowed-models` shortlist with a literal router value. The shortlist narrows only the main agent's router candidates and does not change policy for other model requests.

### Version 1.4.0 (Draft)

- **Added**: §4.1 support for exact provider-scoped model identifiers whose model token contains multiple nonempty slash-separated namespace segments.
- **Clarified**: Namespace separators are preserved for exact matching; glob wildcards continue to match within a model token and MUST NOT cross `/`.
- **Added**: Conformance tests T-MAF-010, T-MAF-011, and T-MAF-029 with implementation mappings for valid/invalid namespaced syntax and full-suffix matching.
- **Added**: §9.4 lets a main-agent model that is a single expression, on a workflow eligible for routing, resolve to a router value at run time.

### Version 1.3.1 (Draft)

- **Fixed**: §9.4 explicitly includes `engine.model-routing.allowed-models` among model lists that MUST reject reserved router values.

### Version 1.3.0 (Draft)

- **Added**: §9.4 reserves `router` and the `router/` namespace for router values (`router`, `router/economy`, `router/balanced`, `router/robust`), which select model routing and are not aliases.
- **Added**: §8.8 runtime resolution: every alias-capable engine harness runs one shared step, provider-prefixed aliases (`copilot/opus`) are scoped to that provider, exact ids are never rewritten (a live exact id wins over an alias with the same name), and failures use `model_unavailable` / `catalog_unavailable`.
- **Added**: Reserved `models:` keys (§7.1); workflow-defined aliases in the main workflow are merged last (§10.1).
- **Fixed**: §14 mapping for V-MAF-020, which named `claude_engine.go` and a non-existent `codex_tools.go`.

### Version 1.2.0 (Draft)

- **Added**: §13 Safeguards covering max alias-chain depth (R-MAF-S001), UTF-8 validity requirements (R-MAF-S002, R-MAF-S003), out-of-range `effort`/`temperature` handling (R-MAF-S004, R-MAF-S005), and corrupt builtin-alias-map behavior (R-MAF-S006, R-MAF-S007).
- **Added**: §14 Sync Notes mapping §§4–11 to implementation files in `pkg/workflow/` with loop-detection test references (last verified 2026-07-08).
- **Added**: §15 Norms reference table (`V-MAF-*` and `R-MAF-S*` IDs) for all MUST/SHALL requirements in §§4–13.
- **Updated**: Table of Contents to include §§13–15.

### Version 1.1.0 (Draft)

- **Added**: Semver-aware glob matching (§8.4): when multiple catalog entries match a glob, the entry with the highest semantic version is selected; date suffix used as tiebreaker.
- **Added**: Strict character restriction table and prohibited-character list for all identifier segments (§4.1); new validation rule V-MAF-006 and test cases T-MAF-008/009.
- **Added**: Runtime cycle detection (§8.6.2): resolver MUST maintain a per-call visited set and fail fast on re-entrant alias expansion; added V-MAF-013 and T-MAF-042.
- **Enhanced**: Compile-time cycle detection (§8.6.1): expanded from a single sentence to a full DFS algorithm with error-message requirements.
- **Added**: Models payload merge algorithm pseudocode (§10.2) making the three-layer merge semantics explicit.
- **Added**: Merge precedence test T-MAF-033 (builtin-only keys are preserved).

### Version 1.0.0 (Draft)

- Initial specification defining model identifier syntax, URL-style parameter encoding, alias map format, fallback resolution algorithm, builtin aliases, merge precedence, and compliance tests.
- Defined `effort` parameter with `low | medium | high` values.
- Defined `temperature` parameter with `[0.0, 2.0]` range.
- Reserved future parameter names: `top-p`, `top-k`, `max-tokens`, `seed`, `stop`.

---

*Copyright © 2026 GitHub Agentic Workflows Team. All rights reserved.*
