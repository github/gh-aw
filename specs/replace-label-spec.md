---
title: replace-label Safe-Output Type Specification
description: Formal W3C-style specification for the replace-label safe-output type in GitHub Agentic Workflows
sidebar:
  order: 1005
---

# replace-label Safe-Output Type Specification

**Version**: 1.0.3
**Status**: Candidate Recommendation  
**Latest Version**: https://github.com/github/gh-aw/blob/main/specs/replace-label-spec.md  
**Editors**: GitHub gh-aw Team (GitHub, Inc.)  
**Publication Date**: 2026-09-12

---

## Abstract

This specification defines the `replace-label` safe-output type for GitHub Agentic Workflows (gh-aw), a mechanism that enables AI agents to transition label state on GitHub issues and pull requests with targeted GraphQL mutations. The `replace-label` type removes one label and adds another without replacing the target's full label set.

The specification covers the configuration schema, the message schema produced by AI agents, the multi-stage validation pipeline, the GraphQL mutations executed against GitHub, error-handling requirements, security controls, and conformance testing requirements.

## Status of This Document

This is a Candidate Recommendation specification representing the design and implementation of the `replace-label` safe-output type as shipped in gh-aw version 1.0.0. This specification is subject to updates based on implementation feedback, operational experience, and security research. Future versions may introduce additional configuration options or refine validation semantics.

**Governance**: This specification is maintained by the GitHub gh-aw Team and governed by GitHub's research and engineering processes. Feedback and errata should be submitted as issues to the `github/gh-aw` repository.

---

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Concepts and Terminology](#3-concepts-and-terminology)
4. [Data Model](#4-data-model)
5. [Processing Model](#5-processing-model)
6. [GraphQL Interface](#6-graphql-interface)
7. [Error Handling](#7-error-handling)
8. [Security Considerations](#8-security-considerations)
9. [Compliance Testing](#9-compliance-testing)
10. [Examples](#10-examples)
11. [References](#references)
12. [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

Label-based state machines are a common pattern in GitHub issue and pull request workflows. A triage issue may progress from `pending` → `in-review` → `approved`, or a PR review cycle may move from `needs-revision` → `ready-to-merge`. When these transitions are driven by AI agents operating through gh-aw, the canonical implementation using separate `remove-labels` and `add-labels` safe-output messages introduces a race window: between the removal and the addition, the item carries no label — or may be picked up by a concurrent automation that considers the intermediate label-less state valid.

The `replace-label` type avoids replacing the full label set. It uses targeted GraphQL `removeLabelsFromLabelable` and `addLabelsToLabelable` mutations for only the requested labels. This preserves unrelated labels added concurrently after the current state is read. GitHub does not provide a transaction across the two mutations: if one mutation succeeds and the other fails, the target may be left in a partially updated state.

### 1.2 Scope

This specification covers:

- The YAML configuration schema for the `replace-label` key within the `safe-outputs` frontmatter block
- The JSON message schema produced by AI agents when requesting a label replacement
- The multi-stage processing pipeline: schema validation, label allowlist/blocklist enforcement, required-label and title-prefix gate checks, staged-mode preview, targeted label change computation, and GraphQL mutation execution
- The GraphQL mutations used against the GitHub API
- Rate-limit retry semantics and error propagation
- Security controls, including cross-repository access restrictions
- Conformance requirements and test procedures

This specification does NOT cover:

- The `add-labels` safe-output type (separate type with different semantics)
- The `remove-labels` safe-output type (separate type with different semantics)
- Label management outside the context of gh-aw safe outputs (e.g., repository label administration)
- The gh-aw compilation pipeline (defined separately)
- GitHub Actions platform security guarantees
- AI agent prompt engineering or model behavior

### 1.3 Design Goals

The `replace-label` type is designed to satisfy the following goals:

1. **Reduced race window**: The implementation MUST use targeted GraphQL removal and addition mutations rather than a full-label-set write, preserving unrelated labels added after the state read. Both changes are handled in one invocation rather than through separate `remove-labels` and `add-labels` safe-output requests, which is intended to reduce the race window. The mutations are separate and non-transactional, so partial state remains observable between them and one mutation may succeed before the other fails.
2. **Idempotency on missing source label**: If the label to be removed is not present on the target item, the operation MUST still add the new label and succeed, rather than failing.
3. **Least privilege**: Allowlist-based configuration MUST constrain which labels agents may add or remove, limiting the blast radius of a misbehaving agent.
4. **Pre-existing labels**: Labels referenced in `label_to_add` MUST already exist in the repository; the implementation resolves repository label IDs before attempting a mutation and MUST return a hard error when a label is missing.
5. **Safe preview**: Staged mode MUST allow operators to review what the agent would do without applying any changes to the GitHub API.
6. **Consistency with the safe-outputs framework**: Configuration fields (`max`, `target`, `target-repo`, `allowed-repos`, `github-token`, `staged`, `required-labels`, `required-title-prefix`) MUST follow the same semantics as all other safe-output types in gh-aw.

---

## 2. Conformance

### 2.1 Conformance Classes

This specification defines a single conformance class: a **conforming replace-label implementation**. A conforming implementation MUST satisfy all normative requirements (MUST/SHALL) defined in this specification. Optional features (SHOULD/MAY) are not required for conformance but are RECOMMENDED for production use.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

Normative requirements are additionally identified by a short requirement code of the form **RL-NNN** (e.g., **RL-001**). These codes are the stable identifiers used in the compliance testing section.

### 2.3 Compliance Levels

| Level | Description | Requirements |
|-------|-------------|--------------|
| **Level 1 — Core** | Minimum viable replace-label support | All MUST/SHALL requirements |
| **Level 2 — Production** | Production-ready deployment | All Level 1 requirements + all SHOULD requirements |

---

## 3. Concepts and Terminology

**Label replacement**: The operation of removing one named label from a GitHub labelable item and adding a different named label with targeted GraphQL mutations.

**Labelable**: A GitHub resource that can carry labels. In this specification, labelable items are GitHub Issues and GitHub Pull Requests.

**Label allowlist** (`allowed-add`, `allowed-remove`): Optional glob pattern lists in the workflow configuration that constrain which labels an agent may add or remove. When absent, no label-name restriction applies.

**Label blocklist** (`blocked`): Optional glob pattern list in the workflow configuration that unconditionally prohibits specific labels from being added or removed, applied after allowlist checks.

**Staged mode**: A preview mode in which the handler logs what it would do but makes no GitHub API calls. Activated by setting `staged: true` in the configuration.

**Triggering item**: The GitHub issue or pull request that caused the workflow to execute, identified from the GitHub Actions event context (`github.event.issue.number` or `github.event.pull_request.number`).

**Temporary ID**: A placeholder identifier used in agent messages when the target item number is not yet known (e.g., a newly created issue whose number is resolved by a prior safe-output handler). Temporary ID resolution is governed by the common gh-aw temporary-ID framework.

**Deterministic pastel color**: A six-character hex color code derived from a label name using a deterministic hash function, producing values in the pastel range (128–191 per RGB channel) for visual readability.

**Count gate**: The mechanism that tracks how many `replace-label` operations have been executed during a single workflow run and enforces the configured `max` limit.

---

## 4. Data Model

### 4.1 Configuration Schema

The `replace-label` type is configured under the `safe-outputs` key in a gh-aw workflow frontmatter block. All fields are optional unless otherwise noted.

```yaml
safe-outputs:
  replace-label:
    allowed-add: ["approved", "done"]          # Glob patterns for labels that may be added
    allowed-remove: ["in-review", "pending"]   # Glob patterns for labels that may be removed
    blocked: ["~*", "*[bot]"]                  # Glob patterns blocked for both add and remove
    max: 5                                     # Max replacements per run (default 5)
    target: "triggering"                       # "triggering" | "*" | explicit number
    target-repo: "owner/repo"                  # Cross-repo target repository
    allowed-repos: ["owner/repo"]              # Allowlist for multi-repo targeting
    github-token: "${{ secrets.TOKEN }}"       # Per-type token override
    required-labels: ["triage"]                # ALL must be present on item before operation
    required-title-prefix: "[Bug]"             # Item title must start with this prefix
    staged: false                              # Preview-only mode; no API calls made
```

#### 4.1.1 Field Definitions

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `allowed-add` | `string[]` | `[]` (any) | Glob patterns for labels the agent is permitted to add. When empty or absent, no add restriction applies. |
| `allowed-remove` | `string[]` | `[]` (any) | Glob patterns for labels the agent is permitted to remove. When empty or absent, no remove restriction applies. |
| `blocked` | `string[]` | `[]` (none) | Glob patterns that are unconditionally prohibited for both add and remove operations. Applied after allowlist checks. |
| `max` | `integer` or GHA expression | `5` | Maximum number of `replace-label` operations permitted in a single workflow run. Supports GitHub Actions expressions (e.g., `${{ inputs.max_labels }}`). |
| `target` | `"triggering"` \| `"*"` \| integer | `"triggering"` | Determines which issue/PR may be targeted. `"triggering"` restricts to the event item; `"*"` permits an `item_number` from the message, or falls back to the event item when absent; an integer pins to a specific item number. |
| `target-repo` | `string` | (current repo) | Default target repository in `owner/repo` format for cross-repository operations. |
| `allowed-repos` | `string[]` | `[]` | Additional repositories the agent may target, beyond `target-repo`. |
| `github-token` | `string` | (workflow default) | GitHub token or GitHub Actions expression for authentication. Overrides the workflow-level token for this type only. |
| `required-labels` | `string[]` | `[]` | ALL listed labels must be present on the target item for the operation to proceed. Items that do not satisfy this gate are skipped (not errored). |
| `required-title-prefix` | `string` | `""` | The target item's title must begin with this prefix for the operation to proceed. Items that do not satisfy this gate are skipped (not errored). |
| `staged` | `boolean` | `false` | When `true`, the handler logs a preview of each operation but makes no GitHub API calls. |

#### 4.1.2 Glob Pattern Semantics

**RL-001**: Glob pattern matching for `allowed-add`, `allowed-remove`, and `blocked` MUST follow the semantics of the `gobwas/glob` library (as used elsewhere in gh-aw), where `*` matches any sequence of characters within a label name and `[...]` denotes a character class.

**RL-002**: A label name MUST match at least one pattern in an allowlist (`allowed-add` or `allowed-remove`) when the list is non-empty. An empty or absent allowlist permits any label name.

**RL-003**: A label name MUST NOT match any pattern in the `blocked` list. Blocklist evaluation MUST occur before allowlist evaluation (it is a security boundary). A label matching a blocked pattern MUST be rejected immediately, regardless of any allowlist entry.

### 4.2 Message Schema

AI agents emit `replace_label` messages as part of the safe-outputs protocol. The following JSON schema defines the message structure:

```json
{
  "label_to_remove": "<string, required>",
  "label_to_add":    "<string, required>",
  "item_number":     "<integer | temporary-ID string, optional>",
  "repo":            "<string 'owner/repo', optional>"
}
```

#### 4.2.1 Message Field Definitions

| Field | Type | Required | Max Length | Description |
|-------|------|----------|------------|-------------|
| `label_to_remove` | `string` | Yes | 128 characters | Name of the label to remove from the target item. The label need not currently be present on the item (see §5.3.4). |
| `label_to_add` | `string` | Yes | 128 characters | Name of the label to add to the target item. The label need not pre-exist in the repository (see §5.4). |
| `item_number` | `integer` or temporary-ID `string` | No | — | Issue or pull request number to target when `target: "*"` is configured. When absent, falls back to the triggering item derived from the GitHub Actions event context. May be a temporary-ID string resolved by the gh-aw temporary-ID framework. |
| `repo` | `string` | No | 256 characters | Target repository in `owner/repo` format. Overrides the configured `target-repo` for this message only. Must satisfy the `allowed-repos` configuration constraint. |

**RL-004**: A conforming implementation MUST reject any `replace_label` message in which `label_to_remove` is absent, empty after trimming, or exceeds 128 characters.

**RL-005**: A conforming implementation MUST reject any `replace_label` message in which `label_to_add` is absent, empty after trimming, or exceeds 128 characters.

**RL-006**: A conforming implementation MUST reject any `replace_label` message in which `repo` is present and exceeds 256 characters.

**RL-007**: A conforming implementation MUST sanitize the string values of `label_to_remove` and `label_to_add` against the standard gh-aw safe-output string sanitization rules before use.

#### 4.2.2 Aliased Item Number Fields

With `target: "*"`, the handler MUST also accept the following field names as aliases for `item_number`:

- `issue_number`
- `pr_number`
- `pull_number`

When multiple aliased fields are present in the same message, `item_number` takes precedence, followed by `issue_number`, `pr_number`, and `pull_number` in that order.

---

## 5. Processing Model

A conforming implementation MUST execute the following pipeline for each `replace_label` message. The stages are ordered; a failure at any stage MUST prevent execution of subsequent stages.

```
 Agent Message (JSON)
        │
        ▼
 ┌─────────────────────┐
 │  Stage 1            │
 │  Schema Validation  │  ← RL-004 – RL-007
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 2            │
 │  Count Gate Check   │  ← max enforcement
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 3            │
 │  Target Resolution  │  ← item_number, repo, target config
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 4            │
 │  Label Validation   │  ← allowed-add, allowed-remove, blocked
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 5            │
 │  Gate Checks        │  ← required-labels, required-title-prefix
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 6            │
 │  Staged Mode Check  │  ← log preview; exit if staged: true
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 7            │
 │  Label Delta        │  ← resolve IDs for requested add/remove labels
 │  Computation        │
 └──────────┬──────────┘
            │
            ▼
 ┌─────────────────────┐
 │  Stage 8            │
 │  GraphQL mutations  │  ← targeted add/remove mutations
 └─────────────────────┘
```

### 5.1 Stage 1: Schema Validation

**RL-008**: The implementation MUST validate each incoming message against the schema defined in §4.2 before any other processing.

**RL-009**: Schema validation MUST be performed by the common gh-aw safe-output validation pipeline (defined in `pkg/workflow/safeoutputs/validation.go`) using the `replace_label` entry with `DefaultMax: 5` and the field map:

| Field | Required | Type | Max Length | Notes |
|-------|----------|------|------------|-------|
| `label_to_remove` | Yes | `string` | 128 | Sanitized |
| `label_to_add` | Yes | `string` | 128 | Sanitized |
| `item_number` | No | issue number or temporary ID | — | — |
| `repo` | No | `string` | 256 | — |

Messages that fail schema validation MUST be rejected with a structured error logged to the GitHub Actions step summary. The workflow run MUST NOT be marked as failed solely due to a validation rejection; the message is silently skipped with a warning.

### 5.2 Stage 2: Count Gate Check

**RL-010**: The implementation MUST track the number of `replace-label` operations executed in the current workflow run. When the count would exceed the configured `max` value, the message MUST be rejected with a warning and processing MUST stop for that message.

**RL-011**: The `max` field MUST support GitHub Actions expressions (e.g., `${{ inputs.max }}`) which are resolved at workflow execution time.

**RL-012**: The default value of `max` MUST be `5` when the field is absent from the configuration.

### 5.3 Stage 3: Target Resolution

#### 5.3.1 Repository Resolution

**RL-013**: The target repository is resolved as follows, in priority order:

1. The `repo` field in the agent message, when present.
2. The `target-repo` configuration field, when present.
3. The repository of the triggering workflow run (the default).

**RL-014**: The resolved repository MUST be in `owner/repo` format. The implementation MUST reject messages with a malformed repository identifier.

**RL-015**: When `allowed-repos` is non-empty, the resolved repository MUST match one of the entries in `allowed-repos`. A message targeting a repository not in this list MUST be rejected with a warning.

#### 5.3.2 Item Number Resolution

**RL-016**: The target item number MUST be resolved from the configured `target` mode before considering agent-supplied fields. Omitted `target` MUST be interpreted as `"triggering"`.

**RL-017**: When no item number can be resolved for the configured target mode, the message MUST be rejected with the error "No issue/PR number available".

#### 5.3.3 Target Mode Enforcement

**RL-018**: When `target` is set to `"triggering"` or omitted, the handler MUST use the triggering item's number and MUST ignore agent-supplied item-number fields.

**RL-019**: When `target` is set to an explicit integer, the handler MUST use that integer and MUST ignore agent-supplied item-number fields.

**RL-020**: Only when `target` is set to `"*"` MAY the handler resolve an item number from `item_number`, `issue_number`, `pr_number`, or `pull_number`, subject to repository constraints. If no agent-supplied number is present, the handler MAY fall back to the triggering item.

**RL-020a**: The privileged handler MUST enforce RL-016 and RL-018 through RL-020 at runtime.

### 5.4 Stage 4: Label Validation

**RL-021**: The implementation MUST evaluate `label_to_remove` against `blocked` and `allowed-remove` (if non-empty), in this order:

1. If `blocked` is non-empty, `label_to_remove` MUST NOT match any pattern. A match MUST reject the label before any allowlist permit is considered.
2. If `allowed-remove` is non-empty, `label_to_remove` MUST match at least one pattern. Failure → reject.

**RL-022**: The implementation MUST evaluate `label_to_add` against `blocked` and `allowed-add` (if non-empty), in this order:

1. If `blocked` is non-empty, `label_to_add` MUST NOT match any pattern. A match MUST reject the label before any allowlist permit is considered.
2. If `allowed-add` is non-empty, `label_to_add` MUST match at least one pattern. Failure → reject.

**RL-023**: Label validation failures MUST be reported as warnings and the message MUST be skipped. The workflow run MUST NOT be marked as failed solely due to a label validation rejection.

### 5.5 Stage 5: Gate Checks

Gate checks require fetching the current state of the target item via the GitHub REST API (`GET /repos/{owner}/{repo}/issues/{issue_number}`) before proceeding.

#### 5.5.1 Required-Labels Gate

**RL-024**: When `required-labels` is non-empty, the implementation MUST retrieve the current labels on the target item and verify that ALL labels in `required-labels` are present. If any required label is absent, the message MUST be skipped (not failed) with an informational log entry.

#### 5.5.2 Required-Title-Prefix Gate

**RL-025**: When `required-title-prefix` is non-empty, the implementation MUST retrieve the title of the target item and verify that it begins with the configured prefix. If the title does not match, the message MUST be skipped (not failed) with an informational log entry.

**RL-026**: Gate check failures MUST result in a `{ success: false, skipped: true }` handler result, distinguishing them from hard errors.

### 5.6 Stage 6: Staged Mode

**RL-027**: When `staged: true` is set in the configuration, the implementation MUST NOT make any GitHub API write calls for this message. Instead, the implementation MUST log a structured preview entry describing what would have been executed, including:

- The target item number
- The target repository
- The label that would be removed (`label_to_remove`)
- The label that would be added (`label_to_add`)
- The item type (issue or pull request)

**RL-028**: Staged mode execution MUST return `{ success: true, staged: true }` from the handler. Note: the operation count IS incremented for staged messages by the `createCountGatedHandler` scaffold (which counts every processed message before delegating to the handler), so staged messages count toward the `max` budget.

### 5.7 Stage 7: Label Set Computation

Immediately before writing, the implementation re-reads the target's current state and computes only the requested add/remove operations from that response. This pre-write response is authoritative for whether `label_to_remove` is present; the Stage 5 response is used for gate checks. The implementation resolves repository label IDs through the shared label helper and does not construct or write a replacement label set.

**RL-029**: The implementation MUST remove only `label_to_remove` when present and MUST issue an idempotent add for `label_to_add` regardless of whether it appears in the state snapshot. This ensures a concurrent removal of the destination label is repaired. It MUST NOT send the full current label set as a write, so labels added by another actor after the state read are preserved.

**RL-033**: The presence of `label_to_remove` on the item MUST be determined from the current labels returned by the pre-write `GET /repos/{owner}/{repo}/issues/{issue_number}` REST call. The Stage 5 response MUST NOT be used as the label-state source for the write.

**RL-034**: When `label_to_remove` is not currently attached to the target item, the implementation MUST proceed with the operation, issue no removal mutation, and add `label_to_add`. The operation MUST NOT fail in this case (see §1.3, Design Goal 2).

### 5.8 Stage 8: GraphQL Label Update

**RL-036**: The implementation MUST execute label changes with targeted GraphQL `removeLabelsFromLabelable` and `addLabelsToLabelable` mutations using the target's node ID and the IDs of only the requested labels. It MUST NOT use `issues.setLabels` or another full-label-set write.

**RL-037**: The GraphQL mutations MUST be retried on transient failures according to the retry policy used by the handler.

**RL-038**: On a successful call, the implementation MUST log:
- The item type (issue or pull request), item number, and repository
- The label that was removed (or a note that the source label was absent and no removal occurred)
- The label that was added
- The updated label names returned by the GraphQL response

**RL-039**: The handler result for a successful operation MUST include the fields `success: true`, `number`, `repo`, `labelRemoved` (null when the source label was absent), `labelAdded`, and `contextType`.

**RL-040**: The handler result MUST include before-state and after-state execution metadata (via `attachExecutionState`) for observability and audit purposes.

---

## 6. GraphQL Interface

### 6.1 Targeted Mutations

The implementation targets individual label IDs with GraphQL mutations:

```
removeLabelsFromLabelable(input: { labelableId, labelIds })
addLabelsToLabelable(input: { labelableId, labelIds })
```

When label-intent metadata is present, the add mutation uses `LabelUpdateInput` values and the `update_issue_suggestions` GraphQL feature.

#### 6.1.1 Inputs

| Parameter | Source |
|-----------|--------|
| `labelableId` | Target issue or pull request node ID |
| `labelIds` | Repository label IDs for the specific labels to add or remove |

**RL-041**: Each mutation MUST contain only the label IDs for the requested additions or removals. The implementation MUST NOT send a complete label list.

**RL-042**: The add mutation MUST include `label_to_add` exactly once.

### 6.2 Concurrency and Execution Semantics

**RL-043**: Targeted mutations MUST preserve labels not explicitly named for removal, including labels added concurrently after the current-state read. The implementation MUST NOT claim a transaction or atomic transition across separate add and remove mutations.

> **Informative note**: The mutations are idempotent and can be retried, but a failure may occur after one mutation has taken effect and before the other succeeds. A successful response verifies the requested add/remove postconditions; it does not provide compare-and-set semantics for the full label set.

---

## 7. Error Handling

### 7.1 Error Categories

| Category | Code | Owning stage | Behavior |
|----------|------|---------------|----------|
| Schema validation failure | `SCHEMA_INVALID` | 5.1 — Schema Validation | Skip message with warning; do not fail run |
| Count gate exceeded | `MAX_EXCEEDED` | 5.2 — Count Gate Check | Skip message with warning; do not fail run |
| Target resolution failure | `TARGET_UNRESOLVABLE` | 5.3 — Target Resolution | Skip message with warning; do not fail run |
| Repository not in allowlist | `REPO_NOT_ALLOWED` | 5.3 — Target Resolution | Skip message with warning; do not fail run |
| Label validation failure | `LABEL_BLOCKED` or `LABEL_NOT_ALLOWED` | 5.4 — Label Validation | Skip message with warning; do not fail run |
| Gate check (required-labels) | `GATE_REQUIRED_LABELS` | 5.5 — Gate Checks | Skip message (`skipped=true`); do not fail run |
| Gate check (title prefix) | `GATE_TITLE_PREFIX` | 5.5 — Gate Checks | Skip message (`skipped=true`); do not fail run |
| GraphQL label mutation failure | `LABEL_UPDATE_FAILED` | 5.8 — GraphQL Label Update | Return hard error; message fails |
| Rate-limit exhausted after retries | `RATE_LIMIT_EXHAUSTED` | 5.8 — GraphQL Label Update | Return hard error; message fails |

**RL-044**: A conforming implementation MUST NOT mark the workflow run as failed for soft-skip errors (schema invalid, count gate, target unresolvable, repo not allowed, label validation failure, gate check failures). These errors MUST be surfaced as workflow warnings only.

**RL-045**: A conforming implementation MUST surface hard errors (GraphQL mutation failure, rate-limit exhaustion) as `core.error()` entries in the GitHub Actions log.

### 7.2 GraphQL Mutation Failure

**RL-046**: When a GraphQL label mutation fails, the implementation MUST log a `core.error()` entry and MUST return `{ success: false, error: <message> }`. Because add and remove are separate mutation fields, one may have taken effect before another fails; the implementation MUST NOT report success unless the postconditions are verified.

**RL-046a**: If GitHub reports that the target or repository cannot be accessed, the implementation MUST report the API failure as a hard error. It MUST NOT infer that the target or repository was deleted or unreachable, or claim that labels were removed.

**RL-046b**: If a mutation fails with a transient server or transport error, the implementation MUST retry according to the retry policy in §7.3. If retries are exhausted, the implementation MUST return `{ success: false, error: <message> }` without reporting a successful replacement.

### 7.3 Rate-Limit Retry Policy

**RL-048**: The label mutation operation (Stage 8) MUST apply the handler's retry policy, including GitHub rate-limit and transient server/transport failures.

### 7.4 Partial-Success Response Handling

A partial-success condition arises when the verified label state does not confirm the requested label additions or removals.

**RL-057**: After successful GraphQL mutations, the implementation MUST verify that the label array satisfies all of the following conditions:

1. `label_to_add` is present.
2. `label_to_remove` is absent (when it was present before the call and was not the same label as `label_to_add`).

If the mutation response satisfies both conditions, the implementation MUST use it without an additional verification read. Otherwise, it MUST re-read the issue labels using the retry policy in §7.3, without repeating the mutation, and use that state for verification and success metadata. If the read fails after retries or with a non-retryable error, the implementation MUST log a hard error and return `{ success: false, error: <message> }`.

**RL-058 (Partial-success outcome)**: If either condition in RL-057 is not satisfied by the verification read, the implementation MUST treat this as a `rejected` outcome and MUST log a `core.error()` entry describing which expected label condition was not met. The implementation MUST return `{ success: false, error: <message> }` in this case.

**RL-059 (No new error code)**: The partial-success condition described in this section MUST be treated as a `rejected` outcome using the existing GraphQL label mutation failure category (Section 7.1). No new error code is introduced for partial-success.

**Rationale:** Targeted mutations avoid overwriting unrelated labels changed concurrently between the read and write. They do not provide an atomic transaction across requested removal and addition. A verification read avoids rejecting successful changes when the mutation response is stale.

---

## 8. Security Considerations

**Safeguard:** The add and remove GraphQL mutations are separate and non-transactional (RL-043, RL-046). The race-window reduction described in §1.3 does not provide an atomic transition: one mutation may take effect before the other fails, leaving a partial update.

### 8.1 Label Allowlist Enforcement

Label allowlists and blocklists are the primary mechanism preventing AI agents from performing unintended or malicious label transitions. For example, a `blocked: ["~*"]` pattern would prohibit any label whose name begins with `~`, while `blocked: ["*[bot]"]` would prohibit adding bot-created labels.

**RL-049**: Allowlist and blocklist evaluation MUST be performed server-side (in the JavaScript handler executing within GitHub Actions), not by the AI agent. Agents MUST NOT be trusted to self-enforce label restrictions.

**RL-049a**: A conforming implementation MUST re-check `label_to_add` against the current server-side allowlist and blocklist state immediately before executing the GraphQL label mutations. If the label is blocked or no longer allowed at that point, the implementation MUST reject the message without calling a mutation.

### 8.2 Cross-Repository Restrictions

By default, `replace-label` operates on the repository of the triggering workflow. Cross-repository operation is opt-in and must be explicitly declared.

**RL-050**: A conforming implementation MUST NOT execute a label replacement on a repository not reachable via the resolved `target-repo` or `allowed-repos` configuration. Unrecognized repository identifiers in agent messages MUST be rejected.

**RL-051**: The GitHub token used for cross-repository operations MUST have `issues: write` permission on the target repository. The implementation SHOULD validate this at startup or log a clear error when the token lacks the required scope.

### 8.3 Label Requirements

Labels referenced in `label_to_add` must pre-exist in the repository. The implementation returns a hard error when a label is not found, consistent with the `add-labels` safe-output type and preventing silent repository side effects.

**RL-052**: The implementation MUST NOT create new labels on behalf of an AI agent. If `label_to_add` does not exist in the target repository, the operation MUST fail with a hard error and the message MUST be rejected.

### 8.4 Required-Labels as an Execution Gate

The `required-labels` configuration field provides an additional execution gate that can be used to constrain when label replacements are permitted. For example, a workflow can require that an issue carries a `triage` label before any agent-driven label transition is allowed.

**RL-053**: The `required-labels` check MUST use the current server-side label state fetched from the GitHub REST API, not any label state provided in the agent message itself.

### 8.5 Token Scope

**RL-054**: The GitHub token used by `replace-label` MUST have the `issues: write` permission (which also covers pull request label operations). This is the minimum required scope.

**RL-055**: The implementation SHOULD use a dedicated per-type token (via `github-token`) when the default workflow token carries broader permissions than required by `replace-label` alone.

### 8.6 Staged Mode as a Security Control

Staged mode provides a mechanism for operators to audit AI agent label-transition behavior before it takes effect.

**RL-056**: When `staged: true`, the implementation MUST NOT call any write API endpoint. Read-only API calls performed during Stage 5 gate checks MAY proceed in staged mode.

The staged-mode preview SHOULD identify the `label_to_add` value that would be revalidated before the write call so operators can compare previewed transitions against protected-label policy before disabling staged mode.

### 8.7 Sync Notes

Review changes to the GraphQL mutation failure and retry semantics in [Section 7](#7-error-handling) against the shared [delivery and adoption contract](safe-output-lifecycle.md). Provider failures, including `404`, MUST NOT establish rejection or deletion without supporting evidence.

---

## 9. Compliance Testing

### 9.1 Test Suite Structure

The test suite for `replace-label` spans two layers:

- **Unit tests** (`actions/setup/js/replace_label.test.cjs`): Test the JavaScript handler in isolation using mocked GitHub API clients.
- **Integration tests** (`pkg/workflow/`): Test Go configuration parsing and schema validation using the common safe-output test infrastructure.

For post-delivery effect checks, see the `replace_label` cases in `pkg/cli/testdata/outcome_conformance.json`. Adoption, provider-error coverage, replay, and survival follow the shared [delivery and adoption contract](safe-output-lifecycle.md#verification) and its lifecycle tests.

### 9.2 Test Requirements

#### 9.2.1 Schema Validation Tests

- **T-RL-001**: Verify that a message with a missing `label_to_remove` is rejected.
- **T-RL-002**: Verify that a message with a missing `label_to_add` is rejected.
- **T-RL-003**: Verify that a message with `label_to_remove` exceeding 128 characters is rejected.
- **T-RL-004**: Verify that a message with `label_to_add` exceeding 128 characters is rejected.
- **T-RL-005**: Verify that a message with `repo` exceeding 256 characters is rejected.
- **T-RL-006**: Verify that a valid message passes schema validation without error.
- **T-RL-009**: Verify that the common validation-config generator includes the `replace_label` default and field rules.

#### 9.2.2 Count Gate Tests

- **T-RL-010**: Verify that the operation succeeds when count < max.
- **T-RL-011**: Verify that the operation is rejected when count = max (gate is exclusive: count must be strictly less than max).
- **T-RL-012**: Verify that the default max of 5 is enforced when `max` is absent from configuration.
- **T-RL-013**: Verify that a GHA expression in `max` passes compile-time validation unchanged for runtime resolution.

#### 9.2.3 Target Authorization Tests

- **T-RL-014**: Verify that an omitted `target` ignores a conflicting agent-supplied item number and uses the triggering item.
- **T-RL-015**: Verify that `target: "triggering"` ignores a conflicting agent-supplied item number.
- **T-RL-016**: Verify that a fixed numeric target ignores a conflicting agent-supplied item number.
- **T-RL-017**: Verify that a fixed numeric target is used when the message omits an item number.
- **T-RL-018**: Verify that `target: "*"` accepts an agent-supplied item number.
- **T-RL-019**: Verify that the handler rejects the message when no target item number can be resolved.

#### 9.2.4 Label Validation Tests

The normative compliance fixtures for the allowlist and blocklist edge cases in
this subsection live in `specs/replace-label-compliance/rl-002-allowlist-enforcement.yaml`
and `specs/replace-label-compliance/rl-003-blocklist-ordering.yaml`.

- **T-RL-020**: Verify that `label_to_add` is accepted when `allowed-add` is empty.
- **T-RL-021**: Verify that `label_to_add` matching a pattern in `allowed-add` is accepted.
- **T-RL-022**: Verify that `label_to_add` not matching any pattern in a non-empty `allowed-add` is rejected.
- **T-RL-023**: Verify that `label_to_add` matching a `blocked` pattern is rejected even when it also matches `allowed-add`.
- **T-RL-024**: Verify that `label_to_remove` matching a `blocked` pattern is rejected.
- **T-RL-025**: Verify that `label_to_remove` is accepted when `allowed-remove` is empty.
- **T-RL-026**: Verify that `label_to_add` is rechecked against current blocklist state immediately before the label mutations.

Fixture linkage check (2026-08-01):

- [x] T-RL-020 covered by `specs/replace-label-compliance/rl-001-glob-semantics.yaml`
- [x] T-RL-021 covered by `specs/replace-label-compliance/rl-001-glob-semantics.yaml`
- [x] T-RL-022 covered by `specs/replace-label-compliance/rl-001-glob-semantics.yaml`
- [x] T-RL-023 covered by `specs/replace-label-compliance/rl-001-glob-semantics.yaml` and `specs/replace-label-compliance/rl-003-blocklist-ordering.yaml`
- [x] T-RL-024 covered by `specs/replace-label-compliance/rl-003-blocklist-ordering.yaml`
- [x] T-RL-025 covered by `specs/replace-label-compliance/rl-002-allowlist-enforcement.yaml`

Error-category fixture: `specs/replace-label-compliance/rl-004-error-categories.yaml` records one scenario for each §7.1 category, including its owning stage and result. `TestFormalReplaceLabelErrorCategoryFixture` checks that the fixture remains complete and its stage assignments match this table.

#### 9.2.5 Gate Check Tests

- **T-RL-030**: Verify that an item satisfying all `required-labels` proceeds to the mutation stage.
- **T-RL-031**: Verify that an item missing a required label is skipped (`skipped: true`) without failing.
- **T-RL-032**: Verify that an item with a title matching `required-title-prefix` proceeds.
- **T-RL-033**: Verify that an item whose title does not match `required-title-prefix` is skipped without failing.

#### 9.2.6 Label Delta Tests

- **T-RL-040**: Verify that when `label_to_remove` is on the item, it is removed and `label_to_add` is added.
- **T-RL-041**: Verify that when `label_to_add` does not exist in the repository, ID resolution fails with a hard error.
- **T-RL-044**: Verify that when `label_to_remove` is not on the item, the handler adds `label_to_add` without removing any label.
- **T-RL-045**: Verify that the handler derives label presence from the immediate pre-write REST reread, not the earlier Stage 5 gate-check response, and adds `label_to_add` when the source is absent from both the pre-write response and repository.

#### 9.2.7 GraphQL Label Mutation Tests

- **T-RL-037**: Verify that transient GraphQL mutation failures exhaust the retry policy and return a hard error.
- **T-RL-046a**: Verify that a target-not-found or permission failure is rejected without retrying and logs a hard error.
- **T-RL-046b**: Verify that HTTP 5xx and transport failures are retried and may succeed.
- **T-RL-050**: Verify that only the target node ID and requested label IDs are passed to targeted mutations.
- **T-RL-051**: Verify that the updated label list returned by GraphQL is logged.
- **T-RL-052**: Verify that a GraphQL mutation failure produces a hard error result with `success: false`.
- **T-RL-053**: Verify that `label_to_add` is included exactly once in the add mutation.
- **T-RL-054**: Verify that primary (HTTP 429) and secondary (HTTP 403 with `Retry-After`) rate-limit responses trigger retry behavior.
- **T-RL-056**: Verify that unrelated labels added after the state read are preserved by targeted mutations.

#### 9.2.8 Staged Mode Tests

- **T-RL-060**: Verify that no write API call is made when `staged: true`.
- **T-RL-061**: Verify that the preview log entry includes the correct label names, item number, and repository.
- **T-RL-062**: Verify that staged mode returns `{ success: true, staged: true }`.

#### 9.2.9 Cross-Repository Tests

- **T-RL-070**: Verify that a message with a `repo` in `allowed-repos` is accepted.
- **T-RL-071**: Verify that a message with a `repo` not in `allowed-repos` is rejected.
- **T-RL-072**: Verify that `target-repo` is used as the default when `repo` is absent from the message.
- **T-RL-073**: Verify that a resolved repository must contain exactly one slash with non-empty owner and repository components.

#### 9.2.10 Partial-Success Response Tests

- **T-RL-057**: Verify matching mutation responses need no verification read, and stale responses are verified by a read without repeating the mutation.
- **T-RL-058**: Verify that a persistent mismatch or failed verification read produces a hard error.
- **T-RL-059**: Verify that partial success uses the existing label-update failure category and introduces no new error code.

### 9.3 Compliance Checklist

| Requirement | Test ID(s) | Level | Status |
|-------------|------------|-------|--------|
| RL-001 Glob pattern matching semantics | T-RL-020 – T-RL-025 | 1 | Required |
| RL-002 Allowlist enforcement | T-RL-021, T-RL-022, T-RL-025 | 1 | Required |
| RL-003 Blocklist enforcement | T-RL-023, T-RL-024 | 1 | Required |
| RL-004 label_to_remove required | T-RL-001 | 1 | Required |
| RL-005 label_to_add required | T-RL-002 | 1 | Required |
| RL-006 repo max length | T-RL-005 | 1 | Required |
| RL-007 String sanitization | T-RL-006 | 1 | Required |
| RL-010 Count gate enforcement | T-RL-010, T-RL-011 | 1 | Required |
| RL-012 Default max = 5 | T-RL-012 | 1 | Required |
| RL-016 Target mode precedence | T-RL-014 – T-RL-018 | 1 | Required |
| RL-017 No item number error | T-RL-019 | 1 | Required |
| RL-018 Triggering target authorization | T-RL-014, T-RL-015 | 1 | Required |
| RL-019 Fixed target authorization | T-RL-016, T-RL-017 | 1 | Required |
| RL-020 Wildcard target authorization | T-RL-018 | 1 | Required |
| RL-024 required-labels gate | T-RL-030, T-RL-031 | 1 | Required |
| RL-025 required-title-prefix gate | T-RL-032, T-RL-033 | 1 | Required |
| RL-027 Staged mode no writes | T-RL-060 | 1 | Required |
| RL-029 Label set computation | T-RL-040 | 1 | Required |
| RL-034 Missing label_to_remove proceeds | T-RL-044 | 1 | Required |
| RL-036 Targeted GraphQL label mutations | T-RL-050 | 1 | Required |
| RL-037 Rate-limit retry on mutations | T-RL-054 | 1 | Required |
| RL-014 Repository identifier format | T-RL-073 | 1 | Required |
| RL-041 label_to_add in labels array | T-RL-053 | 1 | Required |
| RL-043 Preserve unrelated concurrent labels | T-RL-056 | 1 | Required |
| RL-057 Verify label state | T-RL-057 | 1 | Required |
| RL-058 Reject partial success | T-RL-058 | 1 | Required |
| RL-059 Reuse label-update failure category | T-RL-059 | 1 | Required |
| RL-050 Cross-repo restrictions | T-RL-070 – T-RL-072 | 1 | Required |
| RL-052 missing repository label ID fails | T-RL-041 | 1 | Required |
| RL-049a Recheck blocklist before write | T-RL-026 | 1 | Required |
| RL-033 Use pre-write REST response for label state | T-RL-045 | 1 | Required |

### 9.4 Normative MUST Coverage Index (§§5–8)

Each MUST-level requirement is mapped to a compliance test ID or an explicit
evidence gap. Test IDs identify the expected conformance case; the evidence table
in [`specs/replace-label-compliance/README.md`](replace-label-compliance/README.md)
records the implementation test or remaining gap.

| Requirement | Test ID(s) or documented gap |
|---|---|
| §5 ordered processing pipeline | `replace_label.test.cjs`: “executes the label pipeline in order and stops before writes on a gate skip.” |
| RL-008 | T-RL-001–006; `TestFormalSchemaRequiredFields` |
| RL-009 | T-RL-009; `TestFormalReplaceLabelRL009_CommonValidationConfig` verifies that the shared validation-config generator emits the `replace_label` entry. |
| RL-010 | T-RL-010–011; `TestFormalCountGate` |
| RL-011 | T-RL-013; `TestFormalReplaceLabelRL011_MaxExpressionPreservedForRuntime` verifies compile-time acceptance and preservation; GitHub Actions resolves the expression at execution time. |
| RL-012 | T-RL-012; `TestFormalReplaceLabelP3_DefaultMaxFive` |
| RL-013 | T-RL-070–072; `TestFormalCrossRepoRestriction` |
| RL-014 | T-RL-073; `actions/setup/js/repo_helpers.test.cjs` (`parseRepoSlug`) verifies valid and malformed repository slugs in the runtime helper. |
| RL-015 | T-RL-070–072; `TestFormalCrossRepoRestriction` |
| RL-016 | T-RL-014–018; `TestFormalReplaceLabelP15_TargetModeEnforcement` |
| RL-017 | T-RL-019 |
| RL-018 | T-RL-014–015 |
| RL-019 | T-RL-016–017 |
| RL-020 | T-RL-018; `TestFormalItemNumberAliases` |
| RL-020a | T-RL-014–019; `TestFormalReplaceLabelP15_TargetModeEnforcement` |
| RL-021 | T-RL-023–024; `TestFormalBlocklistOrdering`, `TestFormalBlocklistSymmetry` |
| RL-022 | T-RL-020–023; `TestFormalBlocklistOrdering`, `TestFormalBlocklistSymmetry` |
| RL-023 | `replace_label.test.cjs`: warning-only assertions for target resolution, repository rejection, label validation, and count/gate skips. |
| RL-024 | T-RL-030–031; `TestFormalRequiredLabelsGate` |
| RL-025 | T-RL-032–033; `TestFormalTitlePrefixGate` |
| RL-026 | T-RL-030–033; handler tests for skipped gate results |
| RL-027 | T-RL-060–061; **gap:** the staged-preview log text is not asserted directly. |
| RL-028 | T-RL-062; `TestFormalReplaceLabelP9_StagedHandlerResult` |
| RL-029 | T-RL-040; `TestFormalLabelSetComputation` |
| RL-033 | T-RL-045 verifies that the pre-write REST reread, rather than the earlier Stage 5 gate-check response, determines label presence. |
| RL-034 | T-RL-044; `TestFormalReplaceLabelP11_IdempotentMissingRemove` |
| RL-036 | T-RL-050; `TestFormalTargetedLabelMutations` |
| RL-037 | T-RL-054 covers 403/429; `replace_label.test.cjs` retries 5xx and transport timeout, and verifies hard failure after exhaustion. |
| RL-038 | T-RL-051; `replace_label.test.cjs`: “asserts success logs, complete result fields, and execution-state metadata.” |
| RL-039 | `replace_label.test.cjs`: “asserts success logs, complete result fields, and execution-state metadata” checks the exact success-result fields. |
| RL-040 | `replace_label.test.cjs`: “asserts success logs, complete result fields, and execution-state metadata” checks before/after metadata. |
| RL-041 | T-RL-040, T-RL-050; `TestFormalLabelSetComputation` |
| RL-042 | T-RL-053; `TestFormalAddDeduplication` |
| RL-043 | T-RL-056; `github_api_helpers.test.cjs` simulates a concurrent unrelated label addition. |
| RL-044 | `replace_label.test.cjs` asserts warning output and no `core.error()` for missing fields, count, target/repository rejection, label validation, and gate skips. |
| RL-045 | `replace_label.test.cjs` asserts `core.error()` for GraphQL failure, target errors, retry exhaustion, and failed postconditions. |
| RL-046 | T-RL-052; `TestFormalHardErrorOnRESTFail` |
| RL-046a | `replace_label.test.cjs`: target and permission failures are hard errors. |
| RL-046b | `replace_label.test.cjs`: “T-RL-046b retries” and “T-RL-037 returns a hard error after transient retries are exhausted.” |
| RL-048 | T-RL-054; handler test covers 403 and 429 retries. |
| RL-057 | `replace_label.test.cjs` verifies mutation responses and refreshed labels, including verification retries. |
| RL-058 | `TestFormalPartialSuccessRejected`; JS tests cover persistent mismatches and failed verification reads. |
| RL-059 | `TestFormalPartialSuccessNoNewErrorCode` |
| RL-049 | T-RL-020–025; `TestFormalBlocklistOrdering` |
| RL-049a | `TestFormalBlockedLabelAddedViaReplaceLabelMidBlocklistChange_NoWriteAPI` |
| RL-050 | T-RL-070–072; `TestFormalCrossRepoRestriction` |
| RL-051 | **Accepted gap:** target-repository token grants are enforced by GitHub when the GraphQL mutations run; the offline suite cannot verify an issued token's target-repository grant. A denied API call is a hard error, but there is no preflight permission check. |
| RL-052 | T-RL-041; handler test for nonexistent `label_to_add` |
| RL-053 | T-RL-030–031; **gap:** no test substitutes agent-provided label state for the REST response. |
| RL-054 | **Accepted gap [Security]:** `TestFormalSec_P8_TokenScopeMinimum` checks a standalone predicate, not the credential path; no conformance test establishes that the token used by `replace-label` has `issues:write`. |
| RL-055 | **Accepted gap:** the SHOULD is conditional on the workflow token carrying broader grants; verifying token selection and relative scope requires workflow-level credential integration, not the offline handler suite. |
| RL-056 | T-RL-060; `replace_label.test.cjs` asserts staged mode never calls the label mutation helper. |

### 9.5 Accepted-Gap Sync Follow-ups

| Requirement | Accepted gap | Formal test file | Sync follow-up |
|---|---|---|---|
| RL-027 | Staged-preview log text is not asserted directly. | [`replace_label_security_formal_test.go`](../pkg/workflow/replace_label_security_formal_test.go) | Recheck the staged-mode gap when its logging contract changes; add a direct assertion when the contract is stable. |
| RL-051 | The offline suite cannot verify an issued token's target-repository grant or preflight permission. | [`replace_label_security_formal_test.go`](../pkg/workflow/replace_label_security_formal_test.go) | Keep GitHub-enforced authorization limits explicit; revisit if credential-integration coverage is added. |
| RL-053 | No test substitutes agent-provided label state for the REST response. | [`replace_label_security_formal_test.go`](../pkg/workflow/replace_label_security_formal_test.go) | Recheck the REST-source gate when its implementation or tests change; add a substitution case if that path becomes testable. |
| RL-054 | The standalone token-scope predicate does not establish the credential path's `issues:write` grant. | [`replace_label_security_formal_test.go`](../pkg/workflow/replace_label_security_formal_test.go) | Revisit when credential-path integration coverage is introduced. |
| RL-055 | The offline suite cannot verify conditional token selection or relative scope. | [`replace_label_security_formal_test.go`](../pkg/workflow/replace_label_security_formal_test.go) | Revisit when workflow-level credential integration coverage is introduced. |

---

## 10. Examples

### 10.1 Basic Configuration: Approved Review Workflow

A workflow that allows an AI code-review agent to transition pull requests from `in-review` to `approved` or `changes-requested`:

```yaml
safe-outputs:
  replace-label:
    allowed-remove: ["in-review", "changes-requested"]
    allowed-add: ["approved", "changes-requested"]
    blocked: ["~*", "do-not-merge"]
    max: 3
    target: "triggering"
    required-labels: ["in-review"]
```

When the agent emits:

```json
{
  "label_to_remove": "in-review",
  "label_to_add": "approved"
}
```

The handler will:
1. Validate the message schema.
2. Check the count gate (count=0 < max=3 ✓).
3. Resolve the triggering PR as the target.
4. Validate `in-review` against `allowed-remove` ✓, check against `blocked` ✓.
5. Validate `approved` against `allowed-add` ✓, check against `blocked` ✓.
6. Fetch the PR and verify `in-review` is present (required-labels gate ✓).
7. Resolve IDs for `in-review` and `approved`.
8. Execute targeted remove/add GraphQL mutations; unrelated labels are not included in the write.

### 10.2 Missing Source Label: Graceful Add-Only

If the PR in Example 10.1 does not currently carry `in-review` (e.g., a prior run already removed it), the handler proceeds with add-only:

```
Label "in-review" is not present on pull request #42 in owner/repo — will only add "approved"
```

The handler logs `Label "in-review" is not present on pull request #42 in owner/repo — will only add "approved"`.

The handler does not remove `in-review` because it is absent; it adds only `approved`, leaving every other label untouched. The operation succeeds and returns `{ labelRemoved: null, labelAdded: "approved" }`.

### 10.3 Staged Mode Preview

With `staged: true` in the configuration:

```yaml
safe-outputs:
  replace-label:
    staged: true
    target: "*"
    allowed-add: ["done"]
    allowed-remove: ["in-progress"]
```

For the message `{ "label_to_remove": "in-progress", "label_to_add": "done", "item_number": 17 }`, the handler logs:

```
[STAGED] Would replace label "in-progress" → "done" on issue #17 in owner/repo
```

No API write calls are made. The handler returns `{ success: true, staged: true }`.

### 10.4 Non-Existent Label

Given the message `{ "label_to_remove": "needs-review", "label_to_add": "ship-it" }` and `ship-it` not existing in the repository, label ID resolution fails before a mutation. The handler logs:

```
Failed to replace label: Validation Failed
```

The message is rejected with `{ success: false }`. The label must be created in the repository before use.

### 10.5 Cross-Repository Operation

```yaml
safe-outputs:
  replace-label:
    target: "*"
    target-repo: "owner/infra"
    allowed-repos: ["owner/infra", "owner/platform"]
    allowed-add: ["deployed"]
    allowed-remove: ["pending-deploy"]
    github-token: "${{ secrets.INFRA_LABEL_TOKEN }}"
```

Agent message:

```json
{
  "label_to_remove": "pending-deploy",
  "label_to_add": "deployed",
  "item_number": 88,
  "repo": "owner/platform"
}
```

The handler resolves the target repository to `owner/platform` (which is in `allowed-repos`), fetches issue #88 from that repository, and executes targeted GraphQL label mutations using the `INFRA_LABEL_TOKEN` credential.

### 10.6 Blocked Label Rejection

Configuration:

```yaml
safe-outputs:
  replace-label:
    blocked: ["*[bot]", "~*"]
```

Agent message:

```json
{ "label_to_remove": "review-requested", "label_to_add": "~approved" }
```

Stage 4 evaluation:
- `allowed-add` is empty → no allowlist restriction.
- `~approved` matches blocked pattern `~*` → **rejected** with warning:

```
label_to_add validation failed: label "~approved" matches blocked pattern "~*"
```

The message is skipped. The workflow run is not marked as failed.

---

## References

### Normative References

- **[RFC 2119]** Bradner, S., "Key words for use in RFCs to Indicate Requirement Levels", BCP 14, RFC 2119, March 1997. https://www.ietf.org/rfc/rfc2119.txt

- **[GITHUB-REST-LABELS]** GitHub, Inc., "Labels REST API", GitHub REST API Documentation. https://docs.github.com/en/rest/issues/labels

### Informative References

- **[GH-AW-SECURITY]** GitHub gh-aw Team, "GitHub Agentic Workflows Security Architecture Specification", 2026. `specs/security-architecture-spec.md`

- **[GH-AW-CONFIG]** GitHub gh-aw Team, "AWF Config Canonical Sources Specification", 2026. `specs/awf-config-sources-spec.md`

- **[GOBWAS-GLOB]** Gobwas, "glob — Go glob matching library". https://github.com/gobwas/glob

- **[RATE-LIMIT]** GitHub, Inc., "Rate limits for the REST API". https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api

---

## Change Log

### Version 1.0.3 (Revision) — 2026-11-05

- Added owning stages to every §7.1 error category and mapped them to the executable error-category fixture.
- Replaced full-label-set writes with targeted GraphQL add/remove mutations to preserve unrelated concurrent label changes.
- Documented that add and remove mutations are not transactional and may partially apply if one mutation fails.
- Updated the interface, error handling, compliance requirements, and examples to match targeted mutations.

### Version 1.0.2 (Revision) — 2026-09-12

- Clarified that configured target modes take precedence over agent-supplied item numbers.
- Added T-RL-014 through T-RL-018 target authorization tests.

### Version 1.0.1 (Revision) — 2026-06-22

The REST `setLabels` design in this historical revision was superseded by the targeted GraphQL mutations in version 1.0.3.

- Replaced GraphQL mutation (Stage 8) with a single REST `PUT /repos/{owner}/{repo}/issues/{issue_number}/labels` call (`setLabels`), achieving true atomicity: either the entire label set update succeeds or fails with no partial-success scenario.
- Removed Stage 7 label-resolution step (no longer requires node-ID lookup); replaced with label-set computation from the already-fetched issue state.
- Removed §6 GraphQL Interface; added §6 REST Interface describing the `setLabels` endpoint, parameters, and execution semantics.
- Removed RL-046/RL-047 partial-mutation-success requirements (not applicable to single-call REST approach).
- Updated RL-029, RL-034, RL-036, RL-041 – RL-043 to reflect REST semantics.
- Updated examples, compliance checklist, and references accordingly.

### Version 1.0.0 (Candidate Recommendation) — 2026-06-20

- Initial publication of the `replace-label` safe-output type specification.
- Covers configuration schema, message schema, eight-stage processing model, GraphQL mutation, error-handling categories, security considerations, and compliance test suite.
- Normative requirement codes RL-001 through RL-056 established.
- Test IDs T-RL-001 through T-RL-073 defined.

---

*Copyright © 2026 GitHub, Inc. All rights reserved.*
