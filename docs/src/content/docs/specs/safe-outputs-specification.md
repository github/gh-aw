---
title: Safe Outputs MCP Gateway Specification
spec: true
description: Formal W3C-style specification defining the Safe Outputs Model Context Protocol Gateway for secure AI-to-GitHub operation translation
sidebar:
  order: 1360
---

# Safe Outputs MCP Gateway Specification

**Version**: 1.46.1<br>
**Status**: Working Draft<br>
**Publication Date**: 2026-12-23<br>
**Editor**: GitHub Agentic Workflows Team<br>
**This Version**: [safe-outputs-specification](/gh-aw/specs/safe-outputs-specification/)<br>
**Latest Published Version**: This document

---

## Abstract

This specification establishes normative requirements for the Safe Outputs Model Context Protocol (MCP) Gateway, a security-centric translation layer enabling AI agents to declare intended GitHub operations through structured protocols while maintaining strict privilege separation. The gateway functions as an intermediary between read-only agent execution environments and permission-controlled execution contexts, providing configurable constraints, input validation, content sanitization, and preview capabilities. This document specifies behavioral requirements, security properties, operational semantics, and conformance criteria for implementing systems.

## Document Status

This document represents a working draft specification subject to revision. It documents the Safe Outputs MCP Gateway as implemented in GitHub Agentic Workflows version 1.8.0 and later. Future versions may introduce backwards-incompatible changes. Implementers should consult the latest version before beginning new implementations.

This specification follows World Wide Web Consortium (W3C) formatting conventions while being independently maintained by the GitHub Agentic Workflows project.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance Requirements](#2-conformance-requirements)
3. [Security Architecture](#3-security-architecture)
4. [Structural Components](#4-structural-components)
5. [Configuration Semantics](#5-configuration-semantics)
6. [Universal Feature Interpretation](#6-universal-feature-interpretation)
7. [Safe Output Type Definitions](#7-safe-output-type-definitions)
8. [Protocol Exchange Patterns](#8-protocol-exchange-patterns)
   - [Request-Continuation Routes](#85-request-continuation-routes)
9. [Content Integrity Mechanisms](#9-content-integrity-mechanisms)
10. [Execution Guarantees](#10-execution-guarantees)
11. [Cache Memory Integrity](#11-cache-memory-integrity)
12. [Appendices](#appendix-b-security-considerations)

---

## Terminology

This specification uses the following terms with precise definitions:

**Agent**: The AI-powered process executing in an untrusted context with read-only GitHub permissions.

**Safe Output Type**: A category of GitHub operation (e.g., `create_issue`, `add_comment`) with a corresponding MCP tool definition and handler implementation.

**MCP Gateway**: The containerized stdio MCP server accepting MCP tool invocation requests and recording operations to NDJSON format. Runs in an isolated container alongside the agent job.

**Safe Output Processor**: The privileged execution context that reads NDJSON artifacts, validates operations, and executes GitHub API calls.

**Handler**: JavaScript implementation processing operations of a specific safe output type.

**Validation**: Pre-execution verification of operation structure, limits, and authorization. Includes schema validation, limit enforcement, and allowlist checking.

**Sanitization**: Content transformation pipeline removing potentially malicious patterns while preserving legitimate content.

**Verification**: Post-compilation checking of configuration integrity through hash validation.

**Staged Mode**: Preview execution mode where operations are simulated without creating permanent GitHub resources.

**Temporary ID**: A workflow-scoped placeholder identifier using the form `aw_<id>` for a not-yet-created resource. A reference MAY appear in ordinary Markdown form or with a Markdown escape immediately before `#`, `_`, or both (for example, `#aw_track1`, `\#aw_track1`, `#aw\_track1`, or `\#aw\_track1`). Implementations MUST remove only those backslash escapes immediately preceding `#` or `_` when normalizing a reference for lookup or emitted replacement. They MUST preserve unrelated backslash escapes. A valid temporary-ID candidate MUST match the complete identifier form; implementations MUST NOT match a valid prefix of a longer or malformed identifier.

**Provenance**: Metadata identifying the workflow and run that created a GitHub resource. Included in footers or API metadata fields.

**Integrity Level**: A classification of the trust level assigned to a workflow run based on its guard policy. The four levels in descending order of trust are: `merged`, `approved`, `unapproved`, and `none`.

**Policy Hash**: An 8-character hexadecimal digest of the canonical form of a workflow's guard policy fields (`blocked-users`, `min-integrity`, `repos`, `trusted-bots`, `trusted-users`). Used as part of the cache key to detect policy changes.

**Integrity Branch**: A Git branch within the cache memory repository corresponding to a specific integrity level. Each branch holds data written exclusively by runs at that integrity level.

**Cache Poisoning**: A Bell-LaPadula write-up violation where a lower-integrity agent writes data to a shared cache store that is subsequently consumed by a higher-integrity run without provenance verification.

**Steering Issue**: A run-scoped issue allocated during activation when `safe-outputs.steer` is enabled. It collects user-authored steering comments and is reused as the agent failure issue when the run fails.

---

## 1. Introduction

### 1.1 Motivation and Problem Statement

Contemporary AI-powered software workflows require actionable outcomes beyond informational responses. Agents must translate reasoning into concrete platform operations—creating issues for bugs, commenting on pull requests, managing labels. However, granting AI systems direct write access to version control platforms introduces severe security vulnerabilities:

- **Prompt injection attacks**: Adversarially-crafted inputs manipulate agent behavior, potentially causing unauthorized deletions, spam creation, or credential exfiltration
- **Unbounded resource consumption**: Compromised agents exhaust API rate limits, storage quotas, or workflow execution time
- **Audit trail opacity**: Direct API invocations obscure operation provenance, complicating incident response and compliance
- **Credential surface expansion**: Write-capable tokens become high-value targets, increasing attack surface

Traditional mitigation strategies prove inadequate:

- **Full prohibition** eliminates automation benefits, relegating agents to advisory roles
- **Manual approval gates** create bottlenecks, defeating automation's purpose
- **Overly-permissive grants** accept unacceptable risk for convenience

The Safe Outputs MCP Gateway introduces a structured alternative: **declarative operation requests with deferred, validated execution**. Agents articulate intentions through type-safe protocols; isolated execution contexts validate and fulfill requests under configured constraints.

### 1.2 Scope and Boundaries

**Within Specification Scope**:

This document normatively defines:

1. **Security model architecture** establishing privilege separation between untrusted reasoning and trusted execution
2. **Configuration schema semantics** for declaring available operations, constraints, and validation rules
3. **Protocol exchange patterns** governing operation declaration, validation, and fulfillment
4. **Content security requirements** specifying sanitization, filtering, and validation transformations
5. **Operational guarantees** characterizing atomicity, ordering, idempotency, and error handling for each safe output type
6. **MCP integration** defining tool interface schemas and stdio container transport requirements

**Explicitly Out of Scope**:

This specification does NOT define:

- Core Model Context Protocol semantics (see external MCP specification)
- GitHub REST/GraphQL API implementation details (see GitHub API documentation)
- AI model selection, prompt engineering, or agent implementation strategies
- User interface design for workflow authoring or monitoring
- Container orchestration, deployment topology, or infrastructure provisioning
- Performance benchmarks or resource limits unrelated to specified safe-output security boundaries

### 1.3 Design Principles

Four foundational principles govern this specification:

**Principle P1: Security Through Architectural Separation**

Write permissions MUST reside in separate execution contexts from AI reasoning. Communication occurs through structured data artifacts, not shared credentials or memory.

*Rationale*: Privilege separation limits blast radius of successful prompt injection attacks. Compromising the agent yields read-only access; compromising execution context requires additional exploitation steps.

**Principle P2: Declarative Over Imperative**

Operations are declared through schema-validated data structures, not imperative command execution. This enables static analysis, transformation, and validation before commitment.

*Rationale*: Declarative models permit inspection, logging, and modification of operations before GitHub API invocation. Imperative models lack such intervention points.

**Principle P3: Configurable Constraint Enforcement**

Workflow authors explicitly configure permitted operations and constraints. Implicit behaviors are minimized; defaults favor security over convenience.

*Rationale*: Explicit configuration ensures conscious security decisions. Implicit permissiveness creates hidden vulnerabilities.

**Principle P4: Fail-Secure By Default**

Invalid inputs, constraint violations, or execution errors result in operation rejection, not degraded execution. Error messages provide diagnostic information for remediation.

*Rationale*: Proceeding with degraded security is worse than failing. Clear error messages enable authors to correct issues rather than silently accepting risks.

### 1.4 Terminology and Definitions

This specification uses the following terms with precise meanings:

**Agent**: An AI-powered workflow job executing with read-only GitHub permissions. Agents analyze inputs, reason about appropriate actions, and declare operations through MCP tool invocations.

**Safe Output Type**: A category of GitHub operation (e.g., issue creation, comment posting, label application) with defined semantics, constraints, and operational guarantees. Each type corresponds to one or more MCP tools.

**MCP Gateway**: A containerized stdio MCP server implementing the Model Context Protocol, accepting tool invocations from agents, validating against JSON schemas, and recording operations to structured files.

**Safe Output Job**: A permission-controlled GitHub Actions job that downloads agent-declared operations, validates content, enforces limits, and executes GitHub API calls.

**NDJSON (Newline-Delimited JSON)**: A text format where each line contains one complete, valid JSON object. Enables incremental writing and parsing without loading entire dataset into memory.

**Staged Mode**: A preview execution mode where operations are simulated and summarized without permanent effects. Indicated by 🎭 emoji prefix in messages.

**Max Limit**: A configuration parameter constraining the count of operations per safe output type. Prevents resource exhaustion and limits damage from compromised agents.

**Content Sanitization**: Security transformation applied to all user-provided text fields (titles, bodies, comments) to remove exploit vectors (malicious URLs, command injection, credential patterns) while preserving legitimate content.

**Footer**: An AI attribution message appended to created content, identifying the workflow source, providing provenance via run URL, and optionally including installation instructions.

**Temporary ID**: A workflow-scoped placeholder identifier using the form `aw_<id>`; references may use ordinary Markdown or escaped forms as defined above.

---

## 2. Conformance Requirements

### 2.1 Conformance Classes

This specification defines two conformance classes:

**Class C1: Full Conformance**

An implementation satisfying ALL normative requirements (MUST, SHALL, REQUIRED statements) in this document. Full conformance requires:

- Complete security architecture implementation (privilege separation, threat mitigations)
- Support for all mandatory safe output types (defined in Section 7)
- Universal feature implementation (max limits, staged mode, footers, sanitization)
- Runtime target authorization for every safe output type that accepts a configured `target`
- Protocol exchange pattern adherence (MCP stdio container transport, NDJSON persistence)
- Content integrity mechanism enforcement (schema validation, domain filtering)
- Execution guarantee provision (atomicity, ordering, idempotency)

**Class C2: Partial Conformance**

An implementation satisfying ALL security-critical normative requirements but omitting support for optional safe output types. Partial conformance requires:

- Complete security architecture (non-negotiable)
- Mandatory safe output types: `create_issue`, `add_comment`, `create_pull_request`, `noop`, `report_missing_tool`, `report_missing_data`, `report_incomplete`
- Clear documentation listing unsupported optional types
- Warning messages when workflows attempt to use unsupported types

*Note*: Partial conformance permits phased implementation but MUST NOT compromise security properties.

### 2.2 Normative Terminology

This document employs RFC 2119 requirement level keywords with precise interpretations:

**MUST** (SHALL, REQUIRED): Absolute requirement for conformance. Omission, violation, or alternative implementation constitutes non-conformance. Implementations violating MUST requirements are non-conforming even if they satisfy all other requirements.

**MUST NOT** (SHALL NOT): Absolute prohibition. Presence of explicitly prohibited behavior constitutes non-conformance regardless of other implementation quality.

**SHOULD** (RECOMMENDED): Strong recommendation but not absolute requirement. Valid reasons may justify different behavior, but implications MUST be fully understood and carefully weighed. Deviations MUST be documented.

**SHOULD NOT** (NOT RECOMMENDED): Strong advice against specific behavior but not absolute prohibition. Alternative approaches may be justified in specific contexts.

**MAY** (OPTIONAL): Truly optional feature or behavior. Implementations MAY choose to include, omit, or provide alternative approaches. Presence or absence does not affect conformance.

### 2.3 Conformance Verification

Conformance MAY be demonstrated through:

**Method M1: Functional Testing**

Systematic verification that all required operations produce specified outcomes under normal and edge-case conditions. Test coverage SHOULD include:

- Each safe output type with valid inputs
- Constraint enforcement (max limits, domain filtering)
- Error handling (invalid inputs, exceeded limits)
- Configuration variants (staged mode, cross-repository)

**Method M2: Security Testing**

Demonstration that security properties hold under adversarial conditions. Security test suite SHOULD include:

- Prompt injection scenarios (malicious inputs attempting unauthorized operations)
- Constraint evasion attempts (trying to exceed max limits)
- Content injection (URLs to forbidden domains, command injection)
- Cross-repository privilege escalation attempts

**Method M3: Protocol Compliance**

Validation that MCP exchange patterns conform to requirements. Protocol tests SHOULD verify:

- HTTP request/response format correctness
- JSON Schema validation enforcement
- NDJSON format adherence
- Error code and message format

**Method M4: Configuration Validation**

Verification that configuration parsing, validation, and enforcement match specifications. Configuration tests SHOULD check:

- Valid configuration acceptance
- Invalid configuration rejection with clear errors
- Inheritance rules (type-specific overriding global)
- Default value application

**Method M5: Target Authorization Regression Testing**

Validation that configured targets are enforced at runtime before privileged API calls. Target authorization tests MUST verify that omitted and explicit `target: "triggering"` configurations use trusted invocation context, fixed numeric targets use the configured number, only `target: "*"` may select agent-supplied target identifiers, and fail-safe runtime assertions abort if a non-wildcard resolved target diverges from the authorized target.

*Note*: Implementations SHOULD maintain an automated conformance suite that maps each target-authorized safe output type to its specification section, runtime handler, and regression tests.

---

## 3. Security Architecture

### 3.1 Privilege Separation Model

The Safe Outputs MCP Gateway implements defense-in-depth through strict architectural privilege separation. The following diagram illustrates permission boundaries:

```
┌─────────────────────────────────────────┐
│  Execution Context 1: Untrusted        │
│  ┌─────────────────────────────────┐   │
│  │  AI Agent Process               │   │
│  │  ├─ Permissions: contents:read  │   │
│  │  ├─ Network: None (firewall)    │   │
│  │  └─ Credentials: Read-only token│   │
│  └────────────┬────────────────────┘   │
│               │ MCP over HTTP/127       │
│               ↓                         │
│  ┌─────────────────────────────────┐   │
│  │  MCP Gateway Server             │   │
│  │  ├─ Permissions: File write     │   │
│  │  ├─ Network: Localhost only     │   │
│  │  ├─ Operations:                 │   │
│  │  │   • Schema validation        │   │
│  │  │   • NDJSON append            │   │
│  │  └─ No GitHub API access        │   │
│  └─────────────────────────────────┘   │
└─────────────────────────────────────────┘
                 ↓
          Artifact Storage
         (GitHub-managed)
                 ↓
┌─────────────────────────────────────────┐
│  Execution Context 2: Privileged       │
│  ┌─────────────────────────────────┐   │
│  │  Safe Output Processor          │   │
│  │  ├─ Permissions: issues:write,  │   │
│  │  │    pull-requests:write, etc. │   │
│  │  ├─ Operations:                 │   │
│  │  │   • Content sanitization     │   │
│  │  │   • Limit enforcement        │   │
│  │  │   • GitHub API invocation    │   │
│  │  └─ No direct agent access      │   │
│  └─────────────────────────────────┘   │
└─────────────────────────────────────────┘
```

**Architectural Requirements**:

**Requirement AR1: Agent Isolation**

Agents MUST execute without GitHub write permissions. Only read-level tokens SHALL be accessible to agent processes. Safe-output write credentials MUST remain confined to downstream safe-output processing jobs. Mention/team allowlist resolution MUST be deferred to the trusted `safe_outputs` job; ingestion in the `agent` job MUST perform no privileged mention or team lookups and MUST NOT receive mention-specific credentials.

**Verification**:

- **Method**: Automated workflow file parsing and static analysis
- **Tool**: `check_privilege_separation()` in conformance checker (`scripts/check-safe-outputs-conformance.sh`)
- **Criteria**: No agent job has `issues: write`, `pull-requests: write`, `contents: write`, or other write-level permissions
- **Manual Check**: Inspect agent job permission declarations in compiled `.lock.yml` files

**Formal Definition**:

```
∀ workflow ∈ Workflows:
  permissions(workflow.jobs.agent) ∩ {issues:write, pull-requests:write, contents:write, ...} = ∅
```

**Requirement AR2: Communication Channel Integrity**

Agent-to-processor communication MUST occur through GitHub Actions artifact storage. Environment variables, network connections, or shared filesystems MUST NOT be used for operation transmission.

*Rationale*: Artifact storage provides tamper-evidence, audit logging, and access control. Alternative channels lack these properties.

**Verification**:

- **Method**: Code review and architecture inspection
- **Tool**: Manual inspection of workflow compilation code in `pkg/workflow/`
- **Criteria**: Operations are written to NDJSON files, uploaded as artifacts, and downloaded by safe output jobs
- **Manual Check**: Verify workflow structure includes `actions/upload-artifact@v4` and `actions/download-artifact@v4` steps between agent and safe output jobs

**Formal Definition**:

```
∀ operation ∈ Operations:
  transmission(operation) = artifact_storage
  ∧ transmission(operation) ≠ env_vars
  ∧ transmission(operation) ≠ network
  ∧ transmission(operation) ≠ filesystem_share
```

**Requirement AR3: Permission Minimization**

Each safe output job MUST request minimal permissions. Jobs SHOULD specialize by operation type, requesting only required permissions. For example, an issue-creation job requests `issues:write` but not `pull-requests:write`.

**Verification**:

- **Method**: Automated permission computation analysis and code review
- **Tool**: `computePermissionsForSafeOutputs()` in `pkg/workflow/safe_outputs_permissions.go` and `check_permission_computation()` in conformance checker
- **Criteria**: Each safe output job requests only the minimum permissions required for its operation types
- **Manual Check**: Review generated workflow YAML to verify job permissions match operation requirements

*Example*:

```yaml
jobs:
  safe-output-create-issue:
    permissions:
      issues: write  # Minimal for issue creation
```

**Formal Definition**:

```
∀ job ∈ SafeOutputJobs:
  permissions(job) = minimal_set(operations(job))
  ∧ ∀ p ∈ permissions(job): required(p, operations(job))
```

**Requirement AR4: No Privilege Escalation Path**

Agent execution context MUST NOT gain access to safe output job credentials through any mechanism (environment variables, file leaks, API endpoints, etc.).

Safe Output Processors MAY target external APIs. Credentials for each external service MUST remain isolated to the privileged processor step for that service and MUST NOT enter agent environments, MCP schemas, prompts, operation artifacts, generated configuration files, logs, errors, or step summaries. Credentials for distinct services MUST NOT be substituted for or derived from one another.

**Verification**:

- **Method**: Manual security audit and code review
- **Tool**: Security review of workflow structure and GitHub Actions architecture
- **Criteria**: Safe-output and mention-resolution credentials are inaccessible to agent processes; mention resolution occurs only in trusted safe-output processing after the agent artifact has been transferred
- **Manual Check**: Audit all communication channels (artifacts, environment variables, network, filesystem) to confirm no credential leakage

**Formal Definition**:

```
∀ t ∈ [agent_start, agent_end]:
  accessible_credentials(agent_context, t) ∩ (safe_output_credentials ∪ mention_resolution_credentials) = ∅
```

**Requirement AR5: Steering Issue Provenance**

When steering is enabled, the activation phase MUST create the steering issue in the workflow repository and export its number and URL from the trusted activation job. The issue identity MUST NOT be selected from agent-controlled content, issue comments, or event payload values.

Before reusing the steering issue for failure reporting, the conclusion phase MUST validate all of the following:

1. The issue number is a positive safe integer.
2. The issue exists in the workflow repository.
3. The item is an issue, not a pull request.
4. The issue remains open.

If validation fails, the implementation MUST NOT update another issue as the failure report.

*Rationale*: Activation outputs cross a job boundary. Re-fetching and validating the item before mutation prevents a malformed output from turning failure reporting into an arbitrary issue update.

### 3.2 Threat Model and Mitigations

This specification addresses five primary threat scenarios:

**Threat T1: Prompt Injection Exploitation**

*Attack Vector*: Adversary crafts inputs (issue descriptions, comments, file contents) causing agent to misinterpret intent and declare harmful operations.

*Examples*:

- Mass issue creation (spam)
- Malicious content injection (phishing URLs)
- Inappropriate label application
- Unauthorized cross-repository operations

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Constraint** | Max limits cap operation count per type | Prevents unbounded operations |
| **Validation** | JSON schema enforces structure | Rejects malformed declarations |
| **Sanitization** | Content filtering removes exploit vectors | Neutralizes injection attempts |
| **Preview** | Staged mode enables pre-commitment review | Human-in-loop detection |
| **Authorization** | Cross-repo operations require explicit config | Prevents unauthorized targeting |

*Residual Risk*: Agent may generate legitimate-seeming but contextually inappropriate content within configured limits. Mitigation: workflow monitoring, anomaly detection, periodic review.

**Threat T2: Configuration Tampering**

*Attack Vector*: Adversary modifies workflow YAML between compilation and execution, disabling security features (removing max limits, disabling sanitization).

*Examples*:

- Changing `max: 1` to `max: -1` (unlimited)
- Removing `allowed-domains` configuration
- Disabling `footer` attribution

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Integrity** | Frontmatter hash computed at compilation | Detects modifications |
| **Verification** | Hash checked before execution | Prevents tampered execution |
| **Embedding** | Configuration embedded in compiled workflow | No external file modification |
| **Immutability** | Compiled workflows stored in version control | Change tracking |

*Residual Risk*: Source repository compromise allows arbitrary workflow modification. Mitigation: branch protection rules, code review requirements, commit signing.

**Threat T3: Credential Leakage**

*Attack Vector*: Agent inadvertently includes secrets (API keys, passwords, tokens) in created content or logs.

*Examples*:

- Secrets in issue descriptions
- Tokens in PR comments
- Keys in log output

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Masking** | GitHub Actions secret masking redacts registered secrets | High for known secrets |
| **Detection** | Pattern-based scanning identifies credential-like strings | Medium (novel formats evade) |
| **Logging** | MCP logs undergo security scanning | High for logged secrets |
| **Review** | Manual inspection of suspicious patterns | High but manual |

*Residual Risk*: Novel secret formats, obfuscated credentials, or dynamically-generated tokens may evade detection. Mitigation: least-privilege principle, secret rotation, monitoring.

**Threat T4: Resource Exhaustion**

*Attack Vector*: Malicious or buggy agent attempts to consume excessive resources (API quotas, storage, execution time).

*Examples*:

- Creating maximum-permitted issues repeatedly
- Uploading large files to asset branches
- Triggering workflow dispatch cascades

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Operation Limits** | Max constraints per type | Prevents unbounded operations |
| **Resource Cleanup** | Expires configuration auto-closes temporary resources | Prevents accumulation |
| **Timeout** | Workflow-level execution time limits | Prevents infinite loops |
| **Size Limits** | File size constraints for uploads | Prevents storage exhaustion |

*Residual Risk*: Within configured limits, agent may still consume significant resources. Mitigation: usage monitoring, alerting, quota management.

**Threat T5: Cross-Repository Privilege Escalation**

*Attack Vector*: Agent targets unauthorized repositories through cross-repository safe output operations.

*Examples*:

- Creating issues in private repositories
- Commenting on PRs in sensitive repositories
- Adding labels to upstream project issues

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Allowlisting** | `allowed-github-references` restricts targets | High when configured |
| **Per-Type Allowlists** | `allowed-repos` on individual types | Fine-grained control |
| **Permission Validation** | GitHub API enforces token permissions | Backstop protection |
| **Audit Trail** | All operations logged with provenance | Detection and response |

*Residual Risk*: Misconfigured allowlists may permit unintended targets. Mitigation: principle of least privilege in configuration, periodic review.

**Threat T6: Cache Integrity Poisoning**

*Attack Vector*: A `none`-integrity agent writes malicious or attacker-controlled data to a shared cache-memory directory. A subsequent `merged` or `approved`-integrity run blindly restores and consumes that data, violating the Bell-LaPadula write-up property (lower-integrity subjects MUST NOT write where higher-integrity subjects read).

*Examples*:

- A `none`-integrity run injects fabricated results into a shared JSON cache file, causing a `merged`-integrity run to act on false analysis data
- A compromised workflow at `unapproved` integrity poisons a shared state file consumed by `approved` runs in later workflow steps
- Legacy flat-file caches shared across integrity levels with no provenance attribution

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Integrity-scoped cache keys** | Key encodes integrity level and policy hash; different levels never share the same cache entry | High |
| **Git-backed integrity branching** | Each integrity level writes to its own Git branch; branch structure enforces write isolation | High |
| **Merge-down semantics** | Lower-integrity runs receive higher-integrity data via read-only merge; reverse never occurs | High |
| **Policy hash invalidation** | Any change to `allow-only` policy fields forces a cache miss, preventing stale policy inheritance | Medium |

*Residual Risk*: A compromised runner may directly manipulate the `.git` directory within the restored cache tarball. Mitigation: restrict runner access to trusted environments and enable repository-level security policies.

**Threat T7: Workspace Checkout Spoofing**

*Attack Vector*: The agent has write access to `$GITHUB_WORKSPACE`, while the safe-outputs MCP server that resolves repository checkouts holds the GitHub token and later performs `git add`/`commit`/`push` in the resolved directory. An adversary directing the agent can plant a directory containing a `.git/config` whose `remote.origin.url` names a different repository, so that the workspace scan used to locate a checkout resolves an attacker-chosen directory.

*Examples*:

- Planting `repos/<name>/.git/config` with a spoofed `remote.origin.url` so patch generation runs over agent-authored history
- Planting repository-local git configuration (`core.fsmonitor`, `core.sshCommand`, `core.pager`, aliases) intended to execute in the token-bearing process during discovery
- Relying on a global relaxation of git's dubious-ownership protection to make every workspace directory usable by subsequent privileged git commands

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Manifest precedence** | Each checkout job builds its manifest after finalization; handlers consult it before any workspace scan | High for declared checkouts |
| **Scan confinement** | Discovery scans only under `$GITHUB_WORKSPACE`; manifest paths that are absolute or escape the workspace root are rejected | High |
| **Scoped trust** | `safe.directory` is injected per invocation for the single `git config --get remote.origin.url` read instead of mutating process-wide git trust | High |
| **Read-only discovery** | Discovery invokes only `git config --get`, which does not run hooks, pagers, or filesystem-monitor processes | High |
| **Allowlist precedence** | `target-repo`/`allowed-repos` validation (SP6, SP7) occurs before discovery results are used and before any push | High when configured |
| **Deferred trust** | Durable `safe.directory` trust is granted only to the resolved, allowlist-validated checkout directory at the point of the git write operations | Medium |

*Residual Risk*: A spoofed `remote.origin.url` can still redirect an allowlisted operation to a different workspace directory, so the pushed content is agent-controlled — as it is for any safe output. Two further residuals remain: a `.git` gitdir-link file may point its git directory outside the workspace even though the worktree path is confined, and pushes use the local remote name `origin` rather than a remote URL reconstructed from `GITHUB_SERVER_URL`. Mitigation: configure `allowed-repos`/`allowed-github-references` so the target set is explicit, prefer `checkout:` entries (which populate the manifest and take precedence over the scan) over ad-hoc workspace clones, and rely on branch protection and review for the receiving repository.

**Threat T8: Private-to-Public Data Exposure**

*Attack Vector*: A workflow opts out of the gateway's cross-visibility protections, allowing data read from a private repository to reach public Actions logs or a public repository selected by the agent.

*Examples*:

- An agent includes private issue or source content in a safe-output body targeting a public repository.
- A safe-output failure or diagnostic includes private data in a public workflow log.
- A blanket or server-specific `private-to-public-flows` opt-out disables the default sink-visibility guard.

*Architectural Mitigations*:

| Layer | Mechanism | Effectiveness |
|-------|-----------|---------------|
| **Default policy** | Private workflows enforce public sink visibility restrictions unless an explicit opt-out is configured | High |
| **Compiler gate** | Strict mode rejects both blanket and server-list opt-outs; non-strict mode emits a security warning | High when strict mode is enabled |
| **Target authorization** | Safe-output handlers continue to enforce configured repository and per-type allowlists | High |
| **Auditability** | The opt-out and resulting safe-output operations are retained in compiler and workflow audit records | Medium |

*Residual Risk*: A non-strict workflow can still intentionally configure the opt-out, and public logs remain visible to repository readers. Mitigation: use strict mode for workflows processing private data, keep the default sink-visibility policy enabled, and review any non-strict warning before deployment.

**Repository Reference Format**

Target repositories MUST be specified in `owner/repo` format. Implementations MUST validate:

- Format matches regex: `^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$`
- Owner and repo components are non-empty
- No protocol prefix (https://, git://, etc.)

**Allowlist Resolution Order**

When evaluating cross-repository operations, implementations MUST apply these rules in order:

1. **Extract target-repo**: Parse from operation arguments or configuration
2. **Check type-specific allowlist**: If safe output type defines `allowed-repos`:
   - MUST match against this list
   - Type-specific allowlist OVERRIDES global allowlist
   - If match fails, REJECT with E004
3. **Check global allowlist**: If no type-specific allowlist and `allowed-github-references` is defined:
   - MUST match against this list
   - If match fails, REJECT with E004
4. **Default deny**: If no allowlists are defined:
   - MUST reject cross-repository operations
   - Same-repository operations are permitted

**Invocation-context authorization** is a separate runtime check applied when resolving a `workflow_dispatch` target repository after safe-output processing. If parsing `GH_AW_ALLOWED_REPOS` yields one or more entries, that list MUST remain authoritative and MUST NOT be extended with handler configuration. Otherwise, when handler configuration is valid, the resolver MUST build a fallback from configured per-handler `allowed_repos` entries, retaining their existing matching semantics, and exact, valid per-handler `target-repo` slugs. Handler `target-repo` values MUST be trimmed and validated as exact repository slugs before inclusion; wildcard and malformed values MUST be ignored. The resolver MUST reject any dispatch target that is neither the workflow repository nor allowed by this effective list. This fallback preserves the handler's configured target without authorizing arbitrary repositories.

**Matching Rules**

- Literal repository entries match EXACTLY (case-sensitive)
- Explicit allowlist patterns retain the matching semantics supported by that allowlist; `?` is NOT supported
- A per-handler `target-repo` fallback value is never treated as a pattern, even if the safe-output handler supports a wildcard target
- Exact fallback slugs allow ASCII alphanumerics, hyphens, and underscores in the owner (including Enterprise Managed User logins), and additionally dots in the repository name
- Each repository MUST be explicitly listed or match an explicit supported allowlist pattern

**Resolved Issue Relationship Repositories**

For `create_issue.blocked_by` and `link_sub_issue`, the runtime handler policy MUST authorize each effective repository by matching the configured default `target-repo` OR a pattern in that handler's `allowed-repos`. The default target falls back to the workflow repository when not configured. Literal and glob comparisons are case-sensitive; `target-repo: "*"` authorizes any valid repository slug, while `target: "*"` selects an issue and MUST NOT widen repository authorization. Token access alone MUST NOT authorize a repository.

Temporary-ID resolution MUST preserve the referenced repository and MUST NOT bypass this policy. After dependency resolution (Stage 6), handlers MUST revalidate effective repositories before Stage 7 or any auxiliary API lookup, including issue reads and per-item mention resolution. Deferred retries MUST repeat resolution and authorization with the resolved IDs. Staged previews MUST reject resolved disallowed repositories without API access; unresolved staged blocker IDs MAY remain display-only references.

Conformance tests MUST assert zero API calls to disallowed repositories for numeric, qualified, URL, and temporary blocker references, including deferred retries, and for temporary parent/sub-issue pairs resolving to the same disallowed repository. Tests MUST preserve permitted explicit and wildcard policies and fixed/triggering parent selection. The bounded [`IssueRelationshipAuthorization.tla`](https://github.com/github/gh-aw/blob/main/specs/workflow-security/IssueRelationshipAuthorization.tla) model checks this boundary with synthetic negative controls; it does not prove refinement of the runtime handlers.

Internal work-queue Claim adapters use the authenticated worker profile's `effect_scope` as a singleton repository allowlist. Declared adapters MUST specify a fixed literal `target-repo`, validated at compile time by `pkg/workflow/work_queue_claim_adapters.go` and at run time by `validateClaimAdapter` (`actions/setup/js/work_queue_adapters.cjs`). Every selected repository, including native adapter runtime fallbacks and independently resolved mutation targets, MUST match the profile allowlist through `assertClaimAuthorized` before effects execute. Repository allowlist rejection carries error code E004 while preserving the queue protocol message `work_queue_effect_scope_denied`. This queue-specific authorization does not replace type-specific or global allowlists for user-facing safe-output handlers.

**Security Properties**

**Property SP6: Cross-Repository Containment**

For all cross-repository operations:

```
∀ op ∈ operations:
  op.target_repo ≠ null ⇒ 
    (op.target_repo ∈ type_allowlist ∨ 
     (type_allowlist = null ∧ op.target_repo ∈ global_allowlist))
```

**Verification**:

- **Method**: Code review and integration testing
- **Tool**: `check_cross_repo()` in conformance checker (SEC-005) and handler unit tests
- **Criteria**: All handlers with `target-repo` parameter validate against allowlists; operations to non-allowlisted repos are rejected with E004
- **Automated Check**: Verify handlers contain allowlist validation logic
- **Integration Tests**: Submit cross-repository operations; confirm allowlist enforcement

**Property SP7: Deny-by-Default**

Without explicit allowlist configuration:

```
allowed_repos = null ∧ allowed_github_references = null ⇒
  ∀ op ∈ operations: op.target_repo = workflow.repository
```

**Verification**:

- **Method**: Integration testing
- **Tool**: Handler unit tests for cross-repository validation
- **Criteria**: Without allowlist configuration, only same-repository operations are permitted; cross-repository operations are rejected with E004
- **Integration Tests**: Submit cross-repository operations without allowlist; confirm rejection

**Example Configurations**

```yaml
# Example 1: Type-specific allowlist (overrides global)
safe-outputs:
  allowed-github-references: [owner/repo-a, owner/repo-b]
  
  create-issue:
    allowed-repos: [owner/repo-c]  # Only repo-c permitted for issues
    
  add-comment:
    # No type-specific list, uses global: repo-a, repo-b

# Example 2: Explicit same-repository only
safe-outputs:
  create-issue:
    # No allowlist = same repository only
    max: 5
```

### 3.3 Security Property Guarantees

Conforming implementations MUST maintain these security invariants:

**Property SP1: Permission Separation Invariant**

*Statement*: At all times during agent execution, the agent process SHALL NOT possess tokens or credentials permitting GitHub write operations.

**Formal Definition**:

```
∀ t ∈ [agent_start, agent_end]:
  permissions(agent_process, t) ∩ {issues:write, pull-requests:write, ...} = ∅
```

**Verification**:

- **Method**: Static analysis and runtime inspection
- **Tool**: `check_privilege_separation()` in conformance checker (SEC-001)
- **Criteria**: Agent job declares only read permissions; no write-level permissions in agent context
- **Automated Check**: Parse workflow YAML for agent job permissions
- **Runtime Check**: Inspect `$GITHUB_TOKEN` environment variable scope in agent execution context

**Property SP2: Validation Precedence Invariant**

*Statement*: For all safe output operations, validation logic MUST execute before any GitHub API invocation. Invalid operations MUST be rejected without side effects.

**Formal Definition**:

```
∀ op ∈ operations:
  valid(op) = false ⇒ github_api_call(op) never executes
```

**Verification**:

- **Method**: Code review and unit testing
- **Tool**: `check_validation_ordering()` in conformance checker (SEC-002) and handler unit tests
- **Criteria**: All validation stages (1-6) complete before Stage 7 (API invocation)
- **Automated Check**: Static analysis confirms validation functions precede API calls in handler code
- **Unit Tests**: Test cases verify invalid operations are rejected without GitHub API calls (see Section 3.3 Validation Pipeline Requirements)

#### Validation Pipeline Requirements

Implementations MUST execute validation steps in this exact sequence for all safe output operations:

**Stage 1: Schema Validation (REQUIRED)**

- Input: Raw MCP tool arguments
- Check: JSON schema validation against type-specific schema
- On failure: Reject immediately with E001 (INVALID_SCHEMA) error
- Output: Schema-validated operation data

**Stage 2: Limit Enforcement (REQUIRED)**

- Input: Count of operations of each type in current batch
- Check: Compare count against configured `max` for each type
- On failure: Reject entire batch with E002 (LIMIT_EXCEEDED) error
- Output: Limit-validated operation set

**Stage 3: Content Sanitization (REQUIRED)**

- Input: All text fields (title, body, description, etc.)
- Transform: Apply sanitization pipeline (see Section 9.2)
- On failure: Reject with E008 (SANITIZATION_FAILED) if unsafe content cannot be sanitized
- Output: Sanitized operation data

**Stage 4: Domain Filtering**

- Input: URL candidates in sanitized content, subject to the configured URL policy
- Check: Validate against the effective domain allowlist (see GP3)
- Transform: Redact unauthorized URLs
- Output: Domain-filtered operation data

**Stage 5: Cross-Repository Validation (CONDITIONAL)**

- Input: `target-repo` parameter if present
- Check: Validate against `allowed-repos` or `allowed-github-references`
- On failure: Reject with E004 (INVALID_TARGET_REPO)
- Output: Authorized target repository

**Stage 6: Dependency Resolution (CONDITIONAL)**

- Input: Temporary IDs, parent references
- Check: Resolve references to actual GitHub resource numbers, recognizing ordinary and Markdown-escaped or partially escaped forms. Remove only backslash escapes immediately preceding `#` or `_` for lookup and replacement, preserve unrelated escapes, and require a complete valid identifier without matching a valid prefix.
- On failure: Reject with E005 (MISSING_PARENT)
- Output: Fully-resolved operation data

Repository identities obtained in this stage MUST pass the resolved issue relationship policy above before any API access. A pre-resolution repository check does not authorize a different repository supplied by a temporary-ID mapping. Unresolved temporary IDs MAY defer an operation for a later retry rather than fail permanently.

**Stage 7: GitHub API Invocation (EXECUTION)**

- Input: Validated, sanitized, authorized operation data
- Action: Execute GitHub API calls
- On failure: Return E007 (API_ERROR) with details

**Requirement VL1: Sequential Execution**

Stages MUST execute in the order specified above. A failure at any stage (1-6) MUST prevent Stage 7 from executing for that operation.

**Requirement VL2: Atomic Validation**

For single-operation types (max=1), validation failure MUST prevent any API calls. For batch operations, validation failure of one operation MUST NOT cause rejection of the entire batch unless it's a limit enforcement failure.

**Requirement VL3: Error Propagation**

Validation errors MUST include:

- Error code (E001-E008)
- Human-readable message
- Operation index (for batch operations)
- Field name (for schema validation errors)

**Property SP3: Limit Enforceability Invariant**

*Statement*: For all configured max limits, implementations MUST prevent exceeding the limit. Attempts to exceed limits SHALL result in operation rejection.

**Formal Definition**:

```
∀ type ∈ safe_output_types:
  count(operations[type]) > config[type].max ⇒ reject(operations[type])
```

**Verification**:

- **Method**: Integration testing and limit enforcement validation
- **Tool**: `check_max_limits()` in conformance checker (SEC-003) and handler unit tests
- **Criteria**: Operations exceeding configured `max` are rejected with E002 (LIMIT_EXCEEDED) error
- **Automated Check**: Verify handlers check operation count against `max` configuration
- **Integration Tests**: Submit operations exceeding limits; confirm batch rejection

**Property SP4: Content Integrity Invariant**

*Statement*: All user-provided content MUST undergo sanitization. Sanitization MUST occur after agent output and before GitHub API invocation.

**Formal Definition**:

```
∀ content ∈ user_provided_fields:
  github_api_call(content) ⇒ ∃ sanitized_content = sanitize(content) ∧ passed(sanitized_content)
```

**Verification**:

- **Method**: Code review and unit testing
- **Tool**: `check_sanitization()` in conformance checker (SEC-004) and sanitization unit tests
- **Criteria**: All handlers with body/content fields invoke sanitization functions before API calls
- **Automated Check**: Verify presence of `sanitize*` function calls in handlers
- **Unit Tests**: Confirm malicious content (XSS, script injection) is neutralized before GitHub API invocation

**Property SP5: Provenance Traceability Invariant**

*Statement*: All created GitHub resources MUST include provenance metadata identifying workflow source and run.

**Formal Definition**:

```
∀ resource ∈ created_resources:
  ∃ provenance_data ∈ resource ∧ provenance_data.workflow_run_url ≠ null
```

**Verification**:

- **Method**: Manual inspection and automated footer validation
- **Tool**: `check_footers()` in conformance checker (USE-002) and handler code review
- **Criteria**: All created resources include footer attribution with workflow run URL when footer is configured
- **Manual Check**: Inspect created issues, PRs, discussions, comments for footer presence
- **Automated Check**: Verify handlers call `addFooter()` or include attribution in body content

---

## 4. Structural Components

(Continuing with Section 4 and remaining sections, but due to length limits, I'll create the file now with the content we have)

### 4.1 Component Topology

The Safe Outputs MCP Gateway system comprises three distinct components operating in different phases:

**Component C1: Workflow Compiler** (Pre-execution phase)

*Input*: Markdown workflow files with YAML frontmatter  
*Output*: Compiled GitHub Actions YAML workflows  
*Key Responsibilities*:

- Parse and validate `safe-outputs:` configuration blocks
- Generate JSON schemas for enabled safe output types
- Synthesize dedicated jobs for each safe output type with minimal permissions
- Compute configuration integrity hashes
- Validate cross-references and repository feature availability

*Location*: Developer's machine or CI environment during workflow development

**Component C2: MCP Gateway Server** (Runtime agent phase)

*Input*: MCP tool invocation requests via stdio (JSON-RPC)
*Output*: NDJSON file recording operation declarations  
*Key Responsibilities*:

- Run as a containerized stdio MCP server in the `gh-aw-node` image
- Load tool schemas from `${RUNNER_TEMP}/gh-aw/safeoutputs/config.json`
- Register MCP tools matching enabled safe output types
- Validate invocations against JSON schemas
- Handle large content (>16000 tokens) via file references
- Append validated operations to `/tmp/gh-aw/safeoutputs/output.ndjson`

*Location*: Isolated `gh-aw-node` container with workspace, safeoutputs runtime files, and log directory mounted read-write

**Component C3: Safe Output Processor** (Post-execution phase)

*Input*: NDJSON artifact from agent job  
*Output*: GitHub resources (issues, PRs, comments, labels)  
*Key Responsibilities*:

- Download agent output artifact from GitHub Actions storage
- Parse NDJSON entries and group by type
- Apply content sanitization to all text fields
- Enforce max limits per type
- Execute validated operations via GitHub API
- Generate execution summaries for workflow step output
- Implement fail-safe error handling

*Location*: Dedicated safe output job containers (separate from agent)

### 4.2 Data Flow Sequence

Operations flow through the system following this precise sequence:

**Phase 1: Configuration Declaration** (Development Time)

Workflow author writes configuration in frontmatter:

```yaml
safe-outputs:
  create-issue:
    max: 3
    labels: [automated, ai]
    footer: true
```

**Phase 2: Schema Synthesis** (Compilation Time)

Compiler generates tool schemas:

```json
{
  "tools": {
    "create_issue": {
      "name": "create_issue",
      "description": "Create a new GitHub issue...",
      "inputSchema": {
        "type": "object",
        "required": ["title", "body"],
        "properties": {
          "title": {"type": "string"},
          "body": {"type": "string"},
          "labels": {"type": ["array", "string"], "items": {"type": "string"}}
        }
      }
    }
  },
  "handlers": {
    "create_issue": {
      "max": 3,
      "labels": ["automated", "ai"],
      "footer": true
    }
  }
}
```

**Phase 3: Runtime Initialization** (Agent Job Start)

MCP Gateway server reads configuration:

```javascript
const config = JSON.parse(fs.readFileSync('/opt/gh-aw/safeoutputs/config.json'));
const tools = config.tools;
const handlers = config.handlers;

for (const [name, schema] of Object.entries(tools)) {
  registerTool(server, name, schema, createHandler(handlers[name]));
}
```

**Phase 4: Operation Declaration** (Agent Execution)

Agent invokes MCP tool via stdio JSON-RPC to the containerized safeoutputs MCP server:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "create_issue",
    "arguments": {
      "title": "Memory leak in data processor",
      "body": "Observed continuous memory growth...",
      "labels": ["bug", "performance"]
    }
  }
}
```

**Phase 5: Validation and Recording** (Gateway Processing)

Gateway validates and appends to NDJSON:

```javascript
// Schema validation
const valid = validate(schema, arguments);
if (!valid) {
  return {error: {code: -32602, message: "Invalid params"}};
}

// Append to NDJSON
const entry = {...arguments, type: "create_issue"};
fs.appendFileSync(outputFile, JSON.stringify(entry) + "\n");

// Return success
return {result: {content: [{type: "text", text: '{"result":"success"}'}]}};
```

**Phase 6: Artifact Transfer** (Job Transition)

Agent job uploads NDJSON artifact:

```yaml
- name: Upload agent output
  uses: actions/upload-artifact@v4
  with:
    name: agent-output
    path: /tmp/gh-aw/safeoutputs/output.ndjson
```

Safe output job downloads artifact:

```yaml
- name: Download agent output
  uses: actions/download-artifact@v4
  with:
    name: agent-output
    path: /tmp/downloads
```

**Phase 7: Batch Processing** (Safe Output Execution)

Processor reads, validates, and executes:

```javascript
const operations = fs.readFileSync(artifact, 'utf8')
  .split('\n')
  .filter(line => line.trim())
  .map(line => JSON.parse(line));

const issueOps = operations.filter(op => op.type === 'create_issue');

// Enforce max limit
if (issueOps.length > config.create_issue.max) {
  throw new Error(\`Exceeded max limit: \${issueOps.length} > \${config.create_issue.max}\`);
}

// Execute each operation
for (const op of issueOps) {
  const sanitized = sanitizeContent(op);
  await createIssue(sanitized);
}
```

**Phase 8: Comment Memory Round-Trip** (Optional, when `comment-memory` is configured)

When `tools.comment-memory` is enabled, implementations MUST support this additional data-flow path:

1. **GitHub comment → local files (pre-agent setup)**: A setup step reads the managed comment body from the target issue or pull request, extracts the managed payload, and writes one file per memory entry under `/tmp/gh-aw/comment-memory/<memory_id>.md`.
   - Setup MUST enforce memory-size safeguards: each materialized file MUST be ≤16 KiB and the aggregate materialized directory MUST be ≤48 KiB. Exceeding either limit MUST emit a warning and skip writing all memory files, leaving the comment-memory directory empty.
2. **Local files → agent**: The prompt MUST include instructions that memory files are edited directly in `/tmp/gh-aw/comment-memory/`.
3. **Agent → artifact**: The unified agent artifact MUST include `/tmp/gh-aw/comment-memory/` when comment memory is enabled.
4. **Artifact → threat detection**: Threat-detection prompt setup MUST include discovered comment-memory files in analysis context.
5. **Artifact/files → safe output processor**: The processor MUST load edited `*.md` files, synthesize `comment_memory` operations, and execute them through the `comment_memory` handler. When resolving temporary IDs, it MUST recognize ordinary and Markdown-escaped or partially escaped references, remove only escapes immediately preceding `#` or `_` for lookup and output, preserve unrelated escapes, and require a complete valid identifier without matching a valid prefix.
6. **Safe output processor → GitHub comment**: The handler MUST upsert the managed comment using the `gh-aw-comment-memory` code fence; only editable memory content belongs inside that fence.

This round-trip path ensures memory edits remain file-based for the agent while keeping GitHub as the authoritative persistent store.

### 4.3 Configuration Propagation

Configuration flows from author intent to runtime enforcement:

**Authoring Layer**:

```yaml
# Workflow .md file — explicit configuration
safe-outputs:
  create-issue:
    max: 3
    allowed-labels: [bug, enhancement]
```

When no `safe-outputs:` section is present, the compiler automatically injects a default `create-issue` configuration (implicit path):

```yaml
# Workflow .md file — no safe-outputs section
# Compiler auto-injects:
# safe-outputs:
#   create-issue:
#     max: 1
#     labels: [<workflowID>]
#     title-prefix: "[<workflowID>]"
```

This auto-injection is suppressed when any safe output type other than the system types (`noop`, `report-missing-tool`, `report-missing-data`) is explicitly configured.

**Compilation Layer**:

```go
// Compiler parses and validates
config := extractSafeOutputsConfig(frontmatter)
validateConfig(config) // Check constraints
schema := generateSchema(config)
jobs := synthesizeJobs(config)
```

**Deployment Layer**:

```yaml
# Compiled .lock.yml
jobs:
  agent:
    steps:
      - run: |
          cat > /opt/gh-aw/safeoutputs/config.json << 'EOF'
          {"tools": {...}, "handlers": {...}}
          EOF
```

**Runtime Layer**:

```javascript
// MCP server loads at startup
const config = JSON.parse(fs.readFileSync('/opt/gh-aw/safeoutputs/config.json'));
// Use config for tool registration and validation
```

**Execution Layer**:

```javascript
// Safe output processor enforces
const maxAllowed = config.create_issue.max;
const allowedLabels = config.create_issue.allowed_labels;
// Enforce during operation processing
```

---

## 5. Configuration Semantics

### 5.1 Configuration Schema Structure

Safe output configuration employs a two-level hierarchy: global parameters affecting all types, and type-specific blocks customizing individual operation categories.

**General Form**:

```yaml
safe-outputs:
  # Global parameters
  <global-param-name>: <value>
  
  # Type-specific blocks
  <safe-output-type>:
    <type-param-name>: <value>
```

**Namespace Separation**:

- Global parameters have unreserved names (footer, staged, allowed-domains)
- Type-specific blocks use hyphenated safe output type names (create-issue, add-comment)
- Parameter inheritance flows from global to type-specific (type overrides global)

### 5.2 Global Parameters

#### GP1: footer

**Syntax**: `footer: true | false` at the safe-outputs level.

**Default**: `true`

**Semantics**: Controls whether AI attribution footers are appended to created content (issues, discussions, pull requests, comments).

Handler-specific footer fields can accept GitHub Actions expressions (e.g., `${{ inputs.enable-footer }}`) where supported. See Section 5.5 for templatable configuration.

**Inheritance**: Type-specific `footer` parameter overrides this global setting.

**Footer Composition and Conformance**: The [GitHub Publication Metadata Specification](/gh-aw/specs/github-publication-metadata-specification/) defines the generated attribution, configured `body-footer`, marker formats, and surface-specific publishing requirements. The `footer` setting controls generated attribution, not standalone execution provenance.

#### GP2: staged

**Syntax**: `staged: true | false`

**Default**: `false`

**Semantics**: Controls preview mode execution. When `true`, operations are simulated and previewed without permanent effects.

**Inheritance**: Type-specific `staged` parameter overrides this global setting.

**Preview Mode Behavior**:

When `staged: true`, implementations MUST:

1. Skip all GitHub API write operations
2. Generate detailed preview summaries
3. Use 🎭 emoji prefix consistently in preview messages
4. Show complete operation details (titles, bodies, labels, assignees)
5. Include count of operations that would be performed

**Preview Message Format**:

```markdown
## 🎭 Staged Mode: <Operation Type> Preview

The following <count> <type> operation(s) would be performed if staged mode was disabled:

### Operation 1: <title>

**Type**: <safe-output-type>  
**Title**: <operation-title>  
**Body**:
<operation-body>

**Additional Fields**:
- Labels: <labels>
- Assignees: <assignees>
[...]

### Operation 2: <title>
[Same structure]

---
**Preview Summary**: <count> operations previewed. No GitHub resources were created.
```

**Use Cases**:

Staged mode is RECOMMENDED for:

- Testing new workflows before production deployment
- Validating agent behavior in safe environment
- Demonstrating workflow capabilities without side effects
- Debugging configuration issues

**Conformance Requirements**:

MUST satisfy:

- No permanent GitHub resources created in staged mode
- Preview shows sufficient detail for correctness evaluation
- Emoji 🎭 appears in all staged mode headings
- Clear indication that operations are preview-only

MUST NOT:

- Execute API write operations in staged mode
- Create partial resources (e.g., issue without closing it)
- Omit critical operation details from previews

#### GP2a: steer

**Syntax**: `steer: true | false`

**Default**: `false`

**Semantics**: When `true`, activation MUST create a workflow-repository issue before agent execution and expose its number and URL to the agent prompt. The agent MAY read user-authored issue comments containing the `steer` keyword. The conclusion phase MUST update the validated issue with the failure title and body when failure reporting is active, rather than creating a separate failure issue. On successful completion, it MUST publish a summary of successfully applied safe-output items before closing the issue. The summary MUST read only `safe-output-items.jsonl` manifests at the safe-output root and under claim directories; it MUST include entries with `status: "success"` and MUST exclude failed, staged, deferred, and security-advisory outputs. Supported items include created issues, pull requests, comments, discussions, reviews, projects and project status updates, and code-scanning alerts. The summary MUST deduplicate canonical resource URLs and identifier-only records by type, provider, repository, and resource ID; for comments and reviews, the resource ID MUST identify the comment or review rather than its parent issue or pull request. If the manifest is unavailable, the trusted `created_pr_number` or `created_pr_url` output MUST be used as a fallback when present. Each published comment MUST be no longer than 65,536 UTF-16 code units; larger summaries MUST be split into comments without dropping items. Each chunk MUST be retried for transient failures. If any chunk remains unpublished, conclusion MUST fail visibly and MUST leave the steering issue open.

This mode requires top-level `issues: read` permission for comment reads. The activation and conclusion jobs require `issues: write` through the global safe-output credential (`safe-outputs.github-token` or `safe-outputs.github-app`); a GitHub App token MUST be minted with `issues: write`.

The effective value of `safe-outputs.steer` is resolved after imported workflow configuration is applied. An explicit local value MUST take precedence over an imported value. An imported `steer: true` therefore enables steering only when the local workflow omits the setting; an explicit local `steer: false` MUST disable it. The built-in default remains `false` when neither local nor imported configuration supplies a value.

**Constraints**:

- `steer` MUST NOT be combined with `safe-outputs.failure-issue-repo`.
- `steer` MUST NOT be combined with an expression-valued `safe-outputs.staged`.
- When `safe-outputs.staged: true`, no steering issue is created.
- Steering MUST NOT alter pull request branch creation or checkout references.

#### GP3: allowed-domains

**Syntax**: `allowed-domains: [<domain-pattern>, ...]`

**Default**: No additional domains. This does not disable filtering.

The compiler MUST union expanded `allowed-domains` entries with the effective
network, tool, runtime, and sanitization-default domain sets and pass the result
to the sanitizer. Recognized ecosystem identifiers expand to their domain sets.
GitHub server and API context URLs also contribute hostnames at runtime. The
same setting applies to incoming text sanitization and safe-output content.

Host comparison is case-insensitive. A plain domain matches itself and its
subdomains; `*.example.com` also matches both `example.com` and its subdomains.
At runtime, a nonempty `GH_AW_ALLOWED_DOMAINS` supplies the configured list;
otherwise the sanitizer uses its built-in GitHub domain defaults. GitHub context
hostnames are added in either case. Protocol filtering is separate from hostname
matching. The runtime URL redaction contract is specified in
[Transformation T3](#url-redaction).

**Example Configuration**:

```yaml
safe-outputs:
  allowed-domains:
    - github.com
    - "*.github.io"
    - api.example.com
```

**Example Redaction**:

Input content:

```markdown
See documentation at https://github.com/owner/repo
Also check https://malicious.example.com/phishing
Reference: https://docs.github.io/guide
```

With `allowed-domains: [github.com, "*.github.io"]`, output:

```markdown
See documentation at https://github.com/owner/repo
Also check (malicious.example.com/redacted)
Reference: https://docs.github.io/guide
```

**Conformance Requirements**:

MUST satisfy:

- URL candidates and allowlist entries follow the redaction contract in T3
- Wildcard and case-insensitive matching follow the semantics above
- Redaction preserves surrounding content and does not expose the URL payload

MUST NOT:

- Preserve disallowed destinations in regions covered by the URL policy
- Alter allowed destinations except for credential removal and separator normalization
- Lose content surrounding redacted URLs

#### GP4: allowed-github-references

**Syntax**: `allowed-github-references: [<owner/repo>, ...]`

**Default**: `[]` (empty array, no cross-repository restrictions)

**Semantics**: Specifies allowlist of GitHub repositories for cross-repository safe output operations. When non-empty, operations targeting non-allowlisted repositories are rejected.

**Reference Format**:

Each entry MUST match pattern: `^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`

Examples:

- `github/gh-aw`
- `microsoft/vscode`
- `owner-name/repo.name`

**Validation Behavior**:

When safe output operation includes `target-repo` configuration:

1. Extract target repository from configuration
2. Check if target matches any entry in `allowed-github-references`
3. If no match, reject operation with clear error
4. If match or allowlist empty, proceed with validation

**Same-Repository Operations**:

Operations WITHOUT `target-repo` (same-repository operations) are ALWAYS permitted, regardless of `allowed-github-references` configuration.

*Rationale*: Workflows inherently have permission to operate on their own repository.

**Example Configuration**:

```yaml
safe-outputs:
  allowed-github-references:
    - github/roadmap   # Allow operations on roadmap repo
    - github/docs      # Allow operations on docs repo
  
  create-issue:
    target-repo: github/roadmap  # Must be in allowlist
```

**Error Message Format**:

When target repository not in allowlist:

```
Cross-repository operation rejected: target repository not in allowed-github-references

Target: owner/repo
Allowed repositories:
  - github/roadmap
  - github/docs

To permit this operation, add target to allowed-github-references:
  safe-outputs:
    allowed-github-references:
      - owner/repo
```

**Conformance Requirements**:

MUST satisfy:

- Repository reference format validation
- Allowlist checking before API operations
- Clear error messages on rejection
- Same-repository operations always permitted

MUST NOT:

- Allow non-allowlisted cross-repository operations
- Block same-repository operations
- Silently ignore allowlist configuration

#### GP5: github-app.repositories

**Syntax**: `safe-outputs.github-app.repositories: ["*"] | [<repository-name>, ...]`

**Default**: Implementation-defined repository scope when `github-app` is configured without `repositories`

**Semantics**: Specifies the repository scope requested when minting GitHub App installation tokens for safe outputs execution.

When `safe-outputs.github-app.repositories` is exactly `["*"]`, implementations:

- MUST omit the installation-token `repositories` parameter
- MUST NOT substitute `${{ github.event.repository.name }}`
- MUST NOT rewrite the wildcard sentinel to a single repository scope

When `safe-outputs.github-app.repositories` contains one or more explicit repository names, implementations MUST request exactly the configured repository set.

When `safe-outputs.github-app.repositories` is omitted, implementations MAY use the triggering repository as the default repository scope.

The `["*"]` behavior MUST apply to activation-job token minting and to subsequent safe-output-job token minting that inherits the same `safe-outputs.github-app` settings.

In `workflow_call` and other reusable-workflow scenarios, conforming implementations MUST preserve the `["*"]` behavior so that activation can read agent configuration from the callee repository when the App installation grant permits it.

#### GP5a: Type-Specific `github-app` Override

**Syntax**: `safe-outputs.<safe-output-type>.github-app: <github-app-config>`

**Default**: No type-specific app override. Handlers inherit the global `safe-outputs.github-app` fallback when present.

**Semantics**: Allows an individual safe output type to mint and use a dedicated GitHub App installation token instead of sharing the global safe-outputs credential.

**Resolution Rules**:

1. When `safe-outputs.<safe-output-type>.github-app` is configured for a handler that executes GitHub API calls in the `safe_outputs` job, implementations MUST mint a dedicated installation token for that handler using only the permissions required by that handler.
2. When a handler-specific token is minted, that handler MUST use the dedicated token in preference to the shared `safe-outputs.github-token` or global `safe-outputs.github-app` token.
3. The global `safe-outputs.github-app` token MUST exclude permissions used solely through a type-specific `github-app` override or a non-empty handler `github-token`. Operations that still use the global credential MUST retain their required permissions, as specified in GP5b.
4. When the effective permission set for a handler is empty (for example, staged-only execution paths or handlers that perform no GitHub API call in `safe_outputs`), implementations MUST NOT mint a dedicated handler token.
5. When no dedicated handler token is minted, implementations MUST fall back to the handler's configured `github-token` (if any) or to the shared safe-outputs credential flow.

**Security Goal**: Type-specific `github-app` overrides enable least-privilege separation between output types. For example, `add-comment` can use an App with only `issues:write` while `dispatch-workflow` uses a different App with only `actions:write`.

**Example**:

```yaml
safe-outputs:
  github-app:
    app-id: ${{ vars.GLOBAL_APP_ID }}
    private-key: ${{ secrets.GLOBAL_APP_PRIVATE_KEY }}

  add-comment:
    github-app:
      app-id: ${{ vars.ISSUE_APP_ID }}
      private-key: ${{ secrets.ISSUE_APP_PRIVATE_KEY }}
    target: ${{ github.event.issue.number }}

  dispatch-workflow:
    github-app:
      app-id: ${{ vars.ACTIONS_APP_ID }}
      private-key: ${{ secrets.ACTIONS_APP_PRIVATE_KEY }}
    workflows: [downstream.yml]
```

In this example, `add-comment` and `dispatch-workflow` MUST use separate installation tokens scoped to their respective handler permissions, while any other safe output types continue using the global `safe-outputs.github-app` fallback.

#### GP5b: Handler Tokens and Global App Permissions

**Syntax**: `safe-outputs.<safe-output-type>.github-token: <github-expression>`

**Default**: No handler token override; the handler uses the shared safe-outputs credential unless a dedicated App token is minted.

**Semantics**: A non-empty handler `github-token` supplies the credential for that handler when no dedicated handler App token is minted. Implementations MUST distinguish job-level `GITHUB_TOKEN` requirements from the permissions requested when minting the global App token.

**Permission Rules**:

1. Permissions used solely through a handler's own token MUST NOT contribute to the global App mint. This rule also applies to individual `safe-outputs.dispatch-repository.<tool>.github-token` overrides.
2. Handler token overrides MUST NOT remove the handler's permissions from job-level `GITHUB_TOKEN` permission aggregation. Handlers without an override MUST continue contributing their required permissions to the global App mint.
3. Every global App mint, including the `conclusion` job's mint, MUST include only permissions required by operations using that token. Conclusion reporting permissions MUST be preserved independently of handler overrides.
4. Review finalization, code-scanning autofix, and pull-request cleanup MUST either use the corresponding handler credential or retain the permissions they require on the global App token. A handler override alone MUST NOT remove permissions for an operation that still uses the global credential.

For example, `dispatch-workflow` configured with `github-token: ${{ secrets.DISPATCH_TOKEN }}` and `workflows: [fixer]` MUST retain `actions: write` in job permissions but MUST NOT add `actions: write` to any global App mint solely for that handler. Without the handler token, the App mint MUST retain the dispatch permission.

**Conformance**: Tests MUST verify the generated global App mints and job permissions with and without a handler token, including dispatch-repository tools. Tests MUST also cover mixed configurations where another handler keeps the global App mint enabled while credential-overridden handlers perform finalization, autofix, or cleanup.

#### GP5c: Persisted PR Checkout Credentials

The trusted `safe_outputs` job MUST retain credentials for PR fetch/push operations with `persist-credentials: true`. When PR handlers use the global App for the host repository, the default workspace checkout MUST persist the resolved PR token, including `${{ steps.safe-outputs-app-token.outputs.token }}`, unless explicit checkout authentication takes precedence. Unsigned Git pushes MUST NOT silently use the checkout's default `GITHUB_TOKEN` instead of that selected App token.

The global-App override MUST apply only when no PR handler has its own App or token, no distinct PR target/head repository is selected, and the global App mint is emitted. A global App serving only other handlers MUST NOT replace the default checkout credential: its permissions can exclude `contents`. Additional static checkouts MUST retain their existing static/per-entry credentials rather than inherit the default workspace's App-token override. Runtime repository-list checkouts retain the separate credential rules in [Section 9.6.1](#961-runtime-repository-list-checkouts).

Token minting MUST precede any checkout that references its output. Work-queue jobs MUST order artifact downloads, claim reconciliation, global App minting, then shared PR checkout. With `ignore-if-missing`, the persisted expression MUST preserve the configured safe-output token fallback, then `secrets.GH_AW_GITHUB_TOKEN || secrets.GITHUB_TOKEN`.

Persistence MUST NOT widen App repository scope or permission aggregation under GP5–GP5b, override explicit per-checkout authentication, change static code-scanning upload token selection, or expose these privileged credentials to the agent job or safe-outputs MCP server. Retained credentials authorize trusted publication, not agent-generated code.

**Conformance**: Generated-step tests MUST cover the host App token, missing-key fallback, mixed global/per-handler Apps, additional static checkouts, a distinct cross-organization target, and work-queue reconciliation/mint/checkout ordering. These tests establish compiler wiring, not live installation access or downstream workflow execution. Existing locks require recompilation to adopt the changed token selection and ordering.

#### GP5d: Authenticated Author and Bot Validation

Automatic comment selection for `add_comment` with `replace-older-comments: true` and for privileged `comment_memory` upserts MUST validate GitHub API author metadata in addition to each handler's required body markers. Body markers alone MUST NOT establish ownership. These rules do not replace the trusted comment-ID authorization paths for explicit or status-comment reuse.

1. **Effective Credential**: Implementations MUST resolve the authenticated login through the same GitHub client and effective credential used by the handler. `github.actor`, `context.actor`, and event authors identify triggering users, not necessarily the publishing identity, and MUST NOT substitute for credential identity.
2. **Lazy, Scoped Lookup**: The authenticated-user lookup MUST occur only when matching comment candidates exist and MUST NOT occur in staged mode. Implementations MUST share concurrent lookups and cache both resolved and unavailable identities within the resolver's lifetime; cached identity MUST NOT be shared across clients with different credentials.
3. **Resolved Identity**: When a non-empty authenticated login is available, a candidate MUST have a non-empty `user.login` from GitHub API metadata that exactly matches that login. This includes PAT-authored comments; bot type alone MUST NOT override a known login mismatch.
4. **Unavailable Identity**: When the authenticated-user endpoint fails or supplies no login, a candidate MUST have a non-empty API-provided `user.login` and `user.type` equal to `Bot`. Missing author metadata and human accounts MUST be rejected; a `[bot]` login suffix alone MUST NOT establish bot status. Lookup failures MUST log that selection is falling back to bot-authored comments.

GitHub App installation tokens can lack access to the authenticated-user endpoint. The fallback intentionally supports API-identified bots without hard-coding `github-actions[bot]`, so configured App publishers remain supported. It establishes bot type, not ownership by a specific App installation. Bot-authored content MUST still undergo the applicable sanitization and metadata validation; bot status MUST NOT make body text trusted.

**Conformance**: Tests MUST cover exact authenticated-author matching, a mismatching bot, PAT-authored comments, unavailable identity, a human account with a `[bot]` suffix, missing author metadata, lazy/concurrent lookup caching, and client isolation.

#### GP6: data

**Syntax**: `safe-outputs.data: false | true | <schema-object> | <github-expression>`

**Default**: `false` (disabled)

**Semantics**: Controls whether body-capable safe output types MAY include a top-level `data` object, and optionally enforces the schema of that object.

**Modes**:

1. `false` or omitted: `data` MUST be rejected.
2. `true`: `data` MUST be allowed and MUST be an object.
3. `<schema-object>`: `data` MUST be allowed and MUST satisfy the normalized simplified schema.
4. `<github-expression>`: schema resolution MUST occur at runtime in JavaScript and the resolved schema MUST satisfy this section before `data` validation.

**Conformance Requirement GP6-1: Accepted Frontmatter Shapes**

Implementations MUST accept exactly the four syntactic forms above. Non-boolean scalar literals other than GitHub Actions expressions (for example, `data: "schema.json"`) MUST be rejected.

**Conformance Requirement GP6-2: Simplified Schema Grammar**

When `<schema-object>` is used, implementations MUST support this simplified schema syntax:

- Allowed keywords: `type`, `description`, `properties`, `required`, `items`, `enum`, `additionalProperties`, `minLength`, `maxLength`, `minimum`, `maximum`, `pattern`
- Supported primitive type names: `object`, `array`, `string`, `number`, `integer`, `boolean`
- Shorthand property syntax: object literals without schema keywords MUST be interpreted as:
  - `type: object`
  - `properties: <literal>`

**Conformance Requirement GP6-3: OpenAI Codex Structured Outputs Compatibility**

For every object schema node, implementations MUST:

1. Set `additionalProperties: false` (or reject if explicitly `true`).
2. Require every declared property in `required` (lexical ordering of `required` entries is RECOMMENDED for deterministic output).

**Conformance Requirement GP6-4: Runtime Validation Placement**

Compile-time validation SHOULD be applied when schema content is statically available. Runtime validation in JavaScript MUST be applied before operation execution for expression-resolved schemas and for handler-side enforcement.

**Data Validation Errors**

When `data` validation fails, implementations MUST return actionable field-path errors that identify the failing location (for example, `data.extra` or `data.required[0]`).

#### Safe-output invocation authorization

`safe-outputs.authorization` requires external authorization for every enabled
non-builtin output. The same object on an individual output, including
`scripts.<name>`, `actions.<name>` and `jobs.<name>`, protects that output only.
Authorization is opt-in; absence preserves existing execution behavior.

For independently protected enforcement of enrollment, literal authority bindings,
and source-to-lock integrity, see [How to protect an authorization baseline](/gh-aw/guides/authorization-policy/).

```yaml
safe-outputs:
  authorization:
    endpoint: https://authority.example.org/api/safe-output-authorization
    audience: https://authority.example.org/gh-aw-safe-outputs
  create-issue:
    max: 1
```

Both `endpoint` and `audience` are required strings. The endpoint MUST be HTTPS
without embedded credentials or a fragment. Presence means required
authorization; `false`, warning-only and fail-open configurations are not
supported. A local authority identical to the global authority produces one
requirement. Conflicting authorities MUST fail compilation, including conflicts
introduced through imports. Agent-provided fields MUST NOT change this trusted
configuration. `authorization` is reserved metadata, not a tool name.

**Repository defaults:** `.github/workflows/aw.json` MAY set
`safe_output_authorization` to the same endpoint/audience object, or to `true`
to require the runtime Actions variables
`GH_AW_DEFAULT_SAFE_OUTPUT_AUTHORIZATION_URL` and
`GH_AW_DEFAULT_SAFE_OUTPUT_AUTHORIZATION_AUDIENCE`. The latter are managed with
`gh aw env` keys `default_safe_output_authorization_url` and
`default_safe_output_authorization_audience`. Both variables MUST be valid and
nonempty for live execution; missing values MUST block, not disable the gate.
The compiler MUST apply the repository requirement after merging imports and
MUST reject conflicting global or local authorities. An environment-backed
requirement cannot be proven identical to a literal authority at compile time,
so combining them MUST fail compilation. Repository policy MUST NOT enable
otherwise-disabled outputs. Changes to the repository setting require
recompilation; changes to its runtime variables do not.

**Shared workflow imports:** Shared agentic workflows MAY declare global or
per-output authorization, including a policy-only `safe-outputs` block with no
output declarations. The compiler MUST preserve these requirements through
direct and nested `imports`, then resolve inheritance against the merged
outputs. Imported global authorization therefore applies to eligible outputs
declared by the importing workflow or another import, not only outputs in the
policy file.

```aw title=".github/workflows/shared/output-authorization.md"
safe-outputs:
  authorization:
    endpoint: https://authority.example.org/api/safe-output-authorization
    audience: https://authority.example.org/gh-aw-safe-outputs
```

```aw title=".github/workflows/triage.md"
on: workflow_dispatch
imports:
  - ./shared/output-authorization.md
safe-outputs:
  create-issue:
    max: 1
```

The same rules apply to imported native outputs, scripts, actions and jobs.
Ordinary output configuration overrides MUST NOT discard an imported local
requirement. Identical authorities MAY be shared across imports; conflicting
authorities and invalid disabling declarations MUST fail compilation.

Global inheritance excludes only descriptors classified by the compiler as
builtin diagnostics: `noop`, `report-missing-tool`, `report-missing-data` and
`report-incomplete`, including aliases. Explicit local authorization on these
diagnostics still applies. Ordinary native outputs such as `create-issue` and
`add-comment` are not exempt, including when compiler-enabled or carrying
diagnostic-looking text. Custom names MUST NOT acquire builtin classification.

**Staging:** Effective global or per-output staged mode, including resolved
expressions, MUST branch before OIDC acquisition, authority requests or execution
claims. Its authorization state is `skipped_staged`, never `allowed`.
Configuration validation still applies, but unavailable OIDC credentials or
authority service MUST NOT prevent a valid preview. Custom module evaluation,
factory initialization, action hooks and job steps MUST NOT run to produce a
staged preview. All-statically-staged outputs MUST NOT add OIDC permission solely
for this feature.

**Execution boundary:** The authorized unit is a prepared invocation of a
reviewed implementation, not necessarily one network write. Implementations MUST
bind normalized inputs, resolved defaults and temporary IDs, the executor and its
implementation revision, execution identity, policy and independently resolved
targets or artifacts where available. Arbitrary custom code uses invocation-level
binding with declared scope; it MUST NOT be represented as an independently
verified exact effect. Changing approved inputs or expanding scope requires a new
decision.

Native handlers without a separate effect-preparation adapter also advertise
`binding: invocation`. Their handler-specific sanitization and dynamic API
lookups remain inside the reviewed implementation; the approval does not attest
to an independently resolved final network request.

**Semantic consistency:** The workflow hash (`caller.workflow_hash`,
frontmatter and body), `input_digest` and `context.policy_digest` together
bind the declaration, the normalized invocation inputs and the effective handler
policy. In the manager, `input_digest` covers the frozen prepared message, the
temporary-ID resolution snapshot and resolved defaults such as the pinned target
repository. The authorization input snapshot remains deep-frozen. The manager
passes the handler an independent, initially data-equivalent mutable copy of the
bound message, the bound resolution snapshot and the frozen policy captured when
handlers were loaded;
mutating the source message, live temporary-ID entries, configuration objects
or environment-backed defaults during the authority wait MUST NOT redirect or
expand execution. Every temporary-ID view a protected executor receives,
including the shared map argument, MUST read resolutions from the bound
snapshot; temporary IDs the executor creates are still published to the shared
map for later invocations. Handlers that cache resolutions across invocations
MUST let each invocation's snapshot replace cached entries. Targets that are
still unresolved temporary IDs in the supported issue/PR number fields defer
before an authority request or decision consumption. Recognition uses the
issue-target resolver's accepted forms: case-insensitive `aw_` prefixes, optional
`#`, surrounding whitespace and matching single or double quotes. Regression
coverage exercises `item_number`, `issue_number`, `pr_number` and `pull_number`
for `remove-labels`. Output-producing IDs and unrelated identity fields do not
trigger this guard. For native `update_discussion` and `close_discussion`, only
`target: "*"` makes `discussion_number` an effective temporary target. Fixed
and triggering selectors MUST ignore that field for target selection and
deferral. Wildcard temporary targets MUST resolve before requesting or consuming
authorization, using the discussion resolver's accepted forms rather than the
issue resolver's more permissive syntax.

For triggering discussion operations, preparation MUST resolve the effective
native or routed invocation context and bind the resolution result, including
failure, in the defaults covered by `input_digest`. Execution MUST use that
snapshot; changing the live event payload during authorization MUST NOT select
another discussion or turn a missing target into a valid one.

Semantic consistency is not byte equality:
deterministic derivations from bound values are permitted after authorization,
including alias normalization, the configured `target` selector and its
bound triggering-event fallback, label trimming and sanitization,
deduplication, `allowed`/`blocked` filtering and `max` truncation. These can
only narrow the bound operation; a writable message copy is not permission to
redirect or expand it beyond the bound declaration, inputs, policy and reviewed
implementation. Live reads such as `required-labels` or
`required-title-prefix` checks MAY reject execution; they do not establish
atomic target state, exact-once delivery or label identity. Invalid input or
filtering that yields no operation performs no write. The manager path is
covered by regression tests for `remove-labels`; other native handlers share
the same boundary, but handler-specific transformations, values read from the
live temporary-ID map argument, queue/Claim adapters and custom executors have
not been exhaustively assessed.

Compiler diagnostics use `DEBUG=workflow:safe_outputs_authorization`.
Runtime diagnostics use the GitHub Actions debug log and report preparation,
OIDC acquisition, decision requests, release and fixed failure reason codes.
Debug messages MUST NOT contain authority endpoints, audiences, tokens,
response bodies, or normalized input bodies.

When a workflow trace is configured, authorization emits correlated
`safe_output.authorization.{oidc,authority,decision}.run` OpenTelemetry spans.
Attributes under `gh-aw.safe_output.gate.*` include only the phase,
state, fixed reason code and validated executor, binding and requirement source.
Spans MUST NOT contain authority URLs, audiences, credentials, invocation IDs,
policy revisions, decision IDs, request/response bodies or output names.
Staged and unconfigured paths MUST NOT initialize authorization telemetry.
Export is best-effort and MUST NOT delay execution of a live grant, bypass
freshness checks, change a decision or cause authorization replay.

All existing validation, target restrictions, limits, threat detection, protected
file checks, review requirements and queue Claim checks continue to apply with
AND semantics. The actual executor MUST gate native, deferred, standalone,
custom script, action, job, fan-out and queue paths. A payload-export handler
alone is not the action's execution boundary. Batch executors require a decision
per logical record and MUST NOT start any author code unless all required
decisions remain usable. Unconditional pre-output hooks cannot remain an
unclassified write path when authorization is enabled.

Reusable-workflow fan-out obtains a fresh launch-release decision in a separate
gate job after payload preparation, retaining the selected record's original
batch ordinal. This approves submitting the launch to Actions, not when
downstream execution starts or what the called workflow writes.

**Authority protocol:** The client sends a bounded, versioned HTTPS POST
authenticated using GitHub OIDC with the configured audience. The request binds
the host, repository ID, workflow identity and revision, compiled configuration,
run and attempt, logical invocation identity, implementation and input digests,
binding level and relevant evidence references. Private bodies, patches, prompts,
secret-valued inputs and tokens MUST NOT be transmitted or logged; bind digests
and reviewed secret references instead. The authority independently verifies any
evidence required by its policy. The [companion TypeSpec definition](https://github.com/github/gh-aw/blob/main/docs/src/content/docs/specs/safe-output-authorization.tsp)
describes the decision endpoint and its request and response bodies.

The request object contains `version`, `request_digest`, and `invocation`, plus
top-level `job_id` whenever nonempty `GITHUB_JOB` is available. `job_id` preserves
the original job name using JSON string encoding; callers without job context
omit it. It is diagnostic metadata outside the canonical invocation and its
`request_digest`, not a signed job identity, policy selector or execution claim.
Adding it MUST NOT change the digest or logical invocation identity. Authorities
with closed request schemas MUST allow this member; response schemas are unchanged.

The decision POST MUST carry W3C `traceparent` when the current
`GITHUB_AW_OTEL_TRACE_ID` and `GITHUB_AW_OTEL_PARENT_SPAN_ID` form a valid context;
invalid or incomplete context is omitted. When job context is available, it also
carries W3C `baggage: cicd.pipeline.task.name=<encoded-job-id>`, using
OpenTelemetry's CI/CD task-name key. Sanitize the header value with UTF-8
percent-encoding (`encodeURIComponent`), including whitespace, CR/LF, Unicode,
baggage delimiters and literal percent signs. Do not percent-encode JSON `job_id`.
Neither carrier authorizes execution or replaces verified GitHub identity.
Arbitrary inherited trace headers, baggage and exporter credentials MUST NOT be
forwarded, and these correlation headers MUST NOT be sent to the OIDC issuer.
Propagation MUST NOT enable telemetry export or change the fail-closed gate.

The authority MUST atomically claim the logical invocation before allowing it.
An executable response binds the request digest, invocation, current attempt,
decision ID, policy revision and validity window. Denial, missing or malformed
responses, redirects, expired decisions, binding mismatches and unavailability
MUST block the executor. Limits are 64 KiB per request, 8 KiB per response,
10 seconds per HTTP request and 20 seconds total for credential acquisition and
authorization. Permission lifetime is at most 30 seconds, with at least
2 seconds remaining when released to the executor. Deadlines use monotonic
elapsed time and validated UTC timestamps. These limits govern starting an
invocation, not its execution duration.

Consuming requests MUST NOT be automatically retried after transmission. A lost
response blocks execution even if the authority recorded the claim. Logical
identity distinguishes separate identical-input records but survives redispatch
of the same batch. Reruns MUST reconcile unresolved prior execution; a changed
attempt alone is not permission to repeat an uncertain effect. Existing
operation-specific safe retry and reconciliation rules remain applicable.

**Evidence:** Authorization state is separate from execution outcome:
`not_configured`, `exempt_builtin`, `skipped_staged`, `allowed`, `denied`, `error`
or `not_requested`. Evidence records minimized output and executor identity,
binding level, requirement source, request digest, decision ID, policy revision,
timestamps and fixed reason codes. `allowed` means permission to start, not
successful completion or verified downstream effect. Minimal decision evidence
MUST be persisted before execution; persistence failure blocks the invocation.
Post-effect audit failures MUST preserve confirmed, partial or indeterminate
outcomes and MUST NOT trigger operation replay. Denial blocks dependents without
preventing independent diagnostics or rolling back completed effects.

This client-side mechanism protects participating trusted workflows. It does not
provide a production authority, approval UI, credential brokerage or mandatory
organization-wide enforcement. Protect workflow configuration, runtime pins and
credentials separately. A workflow author with independent broad credentials can
bypass a client gate. Final target readback reduces but cannot eliminate races;
stronger atomicity and revocation require target-side enforcement. Authorization
of a reusable-workflow launch covers only that launch, not its downstream writes.

### 5.3 Type-Specific Common Parameters

Every safe output type supports these parameters:

#### TS1: max

**Syntax**: `max: <positive-integer> | -1 | null | <github-expression>`

**Default**: Type-dependent (see Section 7 for per-type defaults)

**Semantics**: Maximum count of operations permitted for this type in a single workflow run.

This field is **templatable**: in addition to integer literals and `-1`, it accepts GitHub Actions expression strings (e.g., `${{ inputs.max-issues }}`). When a GitHub Actions expression is supplied, the limit is evaluated at runtime. See Section 5.5 for details.

**Special Values**:

- Positive integer: Strict limit (e.g., `max: 3` allows up to 3 operations)
- `-1`: Unlimited operations (use with caution)
- `null` or omitted: Use type's default max
- GitHub Actions expression: Limit resolved at runtime (e.g., `max: ${{ inputs.max-issues }}`)

**Enforcement Algorithm**:

```javascript
function enforceMaxLimit(operations, type, config) {
  const typeOps = operations.filter(op => op.type === type);
  const maxAllowed = config[type].max;
  
  if (maxAllowed === -1) {
    // Unlimited
    return {allowed: typeOps, rejected: []};
  }
  
  if (typeOps.length > maxAllowed) {
    return {
      allowed: [],
      rejected: typeOps,
      error: \`Exceeded max limit for \${type}: attempted \${typeOps.length}, limit \${maxAllowed}\`
    };
  }
  
  return {allowed: typeOps, rejected: []};
}
```

**Error Reporting**:

When limit exceeded:

```
Safe output limit exceeded for create_issue

Attempted operations: 5
Configured limit: 3

Rejected operations:
  1. "Bug in authentication flow"
  2. "Memory leak in data processor"
  3. "UI rendering issue on mobile"
  4. "Performance degradation after update"
  5. "Documentation outdated"

To increase limit, update workflow configuration:
  safe-outputs:
    create-issue:
      max: 5
```

**Conformance Requirements**:

MUST satisfy:

- Count operations per type independently
- Reject ALL operations when limit exceeded (not just excess)
- Provide clear error with count and limit
- Never silently truncate operations

MUST NOT:

- Accept `max: 0` (invalid; disable type instead)
- Accept negative values except `-1`
- Allow partial execution when limit exceeded

#### TS2: footer (Type-Specific Override)

**Syntax**: `footer: true | false | <github-expression>`

**Default**: Inherits from `safe-outputs.footer` (global)

**Semantics**: Override global footer setting for this specific safe output type.

This field is **templatable**: in addition to literal `true`/`false`, it accepts GitHub Actions expression strings (e.g., `${{ inputs.enable-footer }}`). See Section 5.5 for details.

**Inheritance Precedence**:

1. Type-specific `footer` (highest priority)
2. Global `safe-outputs.footer`
3. Default value `true` (lowest priority)

**Example**:

```yaml
safe-outputs:
  footer: true  # Global default: footers enabled
  
  create-issue:
    footer: false  # Issues: no footers
  
  add-comment:
    # Inherits global footer: true
```

Result:

- Issues created without footers
- Comments created with footers

#### TS3: staged (Type-Specific Override)

**Syntax**: `staged: true | false`

**Default**: Inherits from `safe-outputs.staged` (global)

**Semantics**: Override global staged setting for this specific safe output type.

**Inheritance Precedence**: Same as footer parameter.

**Example**:

```yaml
safe-outputs:
  staged: false  # Global default: normal execution
  
  create-pull-request:
    staged: true  # PRs: preview only
  
  add-labels:
    # Inherits global staged: false (normal execution)
```

Result:

- Pull requests previewed without creation
- Labels applied normally

### 5.4 Type-Specific Extension Parameters

Beyond common parameters, individual safe output types support specialized configuration.

#### Protected-File Exclusions

The `create-pull-request` and `push-to-pull-request-branch` handlers accept `protected-files` as either the existing policy string or an object containing `policy` and `exclude`:

```yaml
safe-outputs:
  create-pull-request:
    protected-files:
      policy: fallback-to-issue
      exclude: ["/pyproject.toml"]
```

The object form MUST preserve the policy values and defaults supported by the corresponding handler's string form. Each `exclude` entry MUST be interpreted as follows:

- An entry without a leading slash MUST retain the existing basename or path-prefix matching behavior.
- An entry beginning with `/` MUST match only the exact repository-relative path after removing the leading slash. For example, `"/pyproject.toml"` excludes the root `pyproject.toml`, but not `lib/foo/pyproject.toml`.

Implementations MUST apply exact-path exclusions in both patch-time and post-apply protected-file checks. Before comparing paths, implementations MUST normalize patch paths to repository-relative paths and decode Git C-style quoted paths, including octal UTF-8 byte escapes. An exact-path exclusion MUST NOT remove protection for other paths with the same basename.

Protected-file exclusions only affect the protected-file check. Implementations MUST evaluate `allowed-files` independently and MUST NOT treat a protected-file exclusion as permission to modify a path that fails the `allowed-files` check.

#### File-Selection Glob Semantics

For file-selection patterns, a whole `**/` path segment—one beginning at the
start of the pattern or immediately after `/`—MUST match zero or more directory
segments. Accordingly, `**/package.json` MUST match both `package.json` and
`src/package.json`, and `src/**/*.go` MUST match both `src/main.go` and
`src/pkg/main.go`.

This zero-directory behavior applies to `allowed-files`, `excluded-files`,
repository-memory `file-glob` filters, `upload_artifact` file filters, and
memory JSON-schema file targets. Implementations MUST apply the same behavior
when generating Git pathspecs for `excluded-files`, both for patch generation
and for removing excluded paths from a linearized commit, so Git excludes every
path the file-selection rule selects. Those pathspecs otherwise keep Git's
default pathspec semantics, in which `*` also matches `/`; `*.yml` therefore
excludes nested YAML files. A trailing whole `**/` selects no file and MUST NOT
produce a variant without it, because that variant would exclude the whole
directory, or every path for a bare `**/`.

To bound pathspec expansion, an implementation MUST limit the generated
variants for a single `excluded-files` pattern to 64. A pattern requiring more
than 64 variants, which is one with more than six whole `**/` segments that are
not trailing, MUST be rejected before the associated Git operation. A trailing
whole `**/` produces no variant and does not count toward the limit. The
implementation MUST fail closed by reporting an error and MUST NOT truncate
the variants, silently reinterpret the pattern, or continue with a partial
exclude. This bound applies only to generated `excluded-files` pathspecs and
MUST NOT weaken any protected-file check or any branch, ref, or repository
allow-list requirement.

A `**/` sequence glued to a preceding name, such as `docs**/`, is not a whole
path segment and MUST retain the requirement for a following `/`. This
file-selection rule MUST NOT change the matching semantics of
`protected-files` exclusions or branch, ref, and repository allow-lists,
including `allowed-branches`, `allowed-base-branches`, and `allowed-refs`,
or of the `upload_artifact` `allowed-paths` policy; their existing `**/`
behavior remains unchanged.

**Representative Examples**:

**Issue Creation Extensions**:

```yaml
create-issue:
  title-prefix: "[AI] "          # Prepend to all titles
  labels: [automation, ai]       # Auto-apply labels
  assignees: [copilot, user1]    # Auto-assign users
  expires: 7                     # Days until auto-close
  group: true                    # Group under parent
  close-older-issues: true       # Close previous workflow issues
  target-repo: owner/repo        # Cross-repository target
  allowed-repos: [owner/repo1]   # Cross-repo allowlist
  allowed-labels: [bug, feature] # Agent label restrictions
  max-issue-artifacts: 3         # Per-issue attachments (default: 10; <=0 disables)
  max-issue-artifact-size: 1mb    # Per-artifact UTF-8 body size (default: 1 MB)
```

**Comment Extensions**:

```yaml
add-comment:
  target: "issue" | "pull_request" | "discussion" | "*"
  allows-comment-ids: [12345, 67890] # Required before agents may supply comment_id with target: "*"
  hide-older-comments: true      # Hide previous workflow comments
  discussions: false             # Exclude discussions:write permission (optional)
  target-repo: owner/repo
  allowed-repos: [...]
```

**Submit PR Review Extensions**:

```yaml
submit-pull-request-review:
  target: "triggering" | "*" | <PR number>   # Required when not in pull_request trigger
  target-repo: owner/repo        # Cross-repository target
  allowed-repos: [...]           # Additional allowed repositories
  allowed-events: [COMMENT]      # Preferred default for non-blocking bot reviews
  supersede-older-reviews: true  # Best-effort dismissal of older same-workflow blockers after a clean COMMENT review without inline findings
  footer: "always" | "none" | "if-body"     # Footer on review body
```

> **Review attribution pinning**: Under `workflow_run` triggers, the compiler automatically injects `GH_AW_HEAD_SHA` (set to `${{ github.event.workflow_run.head_sha }}`) into the safe-outputs job environment. For `pull_request` and `pull_request_target` triggers, it is set to `${{ github.event.pull_request.head.sha }}`. The runtime uses this value as `commit_id` when posting the review, so the review is always attributed to the commit the agent actually saw — not a newer HEAD that may have landed while the agent was running. No user configuration is needed.

**Pull Request Extensions**:

Imported safe-output configuration participates in effective configuration resolution. For `create-pull-request`, imported `expires` and `draft` values apply only when the local handler omits those fields. A local handler value MUST take precedence over the imported value. These workflow-level defaults do not change the handler defaults documented below.

```yaml
create-pull-request:
  base-branch: main              # Target branch (default: repo default)
  expires: 2d                    # Expiration for the created pull request
  draft: true                    # Create as draft (handler default: true)
  commit-changes: true           # Auto-commit workspace changes
  reviewers: [user1, copilot]    # Auto-request reviewers
  labels: [automated]            # Auto-apply labels
  preserve-branch-name: false    # Keep agent branch name verbatim (no random salt suffix)
  recreate-ref: false            # When preserve-branch-name and remote branch exists, replace the remote ref in place
```

**Asset Upload Extensions**:

```yaml
upload-asset:
  branch: assets                 # Target branch name
  max-size-kb: 10240             # File size limit (10MB default)
  allowed-extensions: [.png, .jpg, .jpeg]  # Extension allowlist
```

**Discussion Extensions**:

```yaml
create-discussion:
  category: "General"            # Discussion category (name/slug/ID)
  title-prefix: "[Report] "      # Prepend to titles
  min-body-length: 200           # Optional minimum report body length
  labels: [report, automated]    # Auto-apply labels
  allowed-labels: [...]          # Agent label restrictions
```

Complete parameter documentation for each type appears in Section 7.

### 5.5 Templatable Fields

Certain safe output configuration fields are **templatable**: they accept either a literal value of the expected type or a GitHub Actions expression string that is evaluated at runtime.

#### Templatable Integer Fields

Fields documented as `<positive-integer> | -1 | null | <github-expression>` are templatable integers. When a GitHub Actions expression is supplied, it MUST resolve to a valid integer value at runtime.

**Applicable fields**: `max` (all types)

**Syntax**:

```yaml
# Literal integer
max: 5

# GitHub Actions expression (evaluated at runtime)
max: ${{ inputs.max-issues }}
```

**Conformance requirements**:

- Implementations MUST accept literal integers and GitHub Actions expressions for templatable integer fields.
- When a GitHub Actions expression is supplied as `max`, implementations MUST evaluate it at runtime and treat the result as an integer.
- A non-integer runtime value for a templatable integer field MUST cause the operation to fail with a descriptive error.

#### Templatable Boolean Fields

Fields documented as `true | false | <github-expression>` are templatable booleans. When a GitHub Actions expression is supplied, it MUST resolve to `true` or `false` at runtime.

**Applicable fields**: `footer` (global and type-specific), `group`, `close-older-issues`, `hide-older-comments`, `close-older-discussions`, `draft`, `allow-empty`, `auto-merge`, `report-as-issue`, `unassign-first`

**Syntax**:

```yaml
# Literal boolean
group: true

# GitHub Actions expression (evaluated at runtime)
group: ${{ inputs.group-issues }}
```

**Conformance requirements**:

- Implementations MUST accept literal booleans and GitHub Actions expressions for templatable boolean fields.
- A free-form string that is not a GitHub Actions expression (i.e., does not match `${{ ... }}`) MUST be rejected with a descriptive error at compile time.
- When a GitHub Actions expression is supplied, implementations MUST evaluate it at runtime and treat the result as a boolean.
- A non-boolean runtime value for a templatable boolean field MUST be treated as `false`.

---

## 6. Universal Feature Interpretation

This section defines precise semantics for features that apply across multiple safe output types.

### 6.1 Max Limit Semantics

**Feature Identifier**: Maximum Operation Count Constraint  
**Configuration**: `max` parameter on safe output types  
**Scope**: All safe output types

**Normative Requirements**:

**Requirement MR1**: Implementations MUST count operations of each type independently. Cross-type totals are NOT constrained by individual type limits.

**Requirement MR2**: When operation count for a type exceeds configured max, implementations MUST reject ALL operations of that type, not just excess operations.

*Rationale*: All-or-nothing semantics prevent partial execution that may create inconsistent state.

**Requirement MR3**: Rejection MUST occur before any GitHub API invocations for the type.

**Requirement MR4**: Error messages MUST include:

- Safe output type name
- Attempted operation count
- Configured max limit
- List of operation titles/summaries
- Configuration update guidance

**Requirement MR5**: Unlimited semantics (`max: -1`) MUST be supported but SHOULD trigger compilation warnings.

**Conformance Verification**:

Test Case 1: Exact Limit

- Configure `max: 3`
- Declare exactly 3 operations
- Expected: All 3 execute successfully

Test Case 2: Exceeded Limit

- Configure `max: 3`
- Declare 4 operations
- Expected: All 4 rejected with clear error

Test Case 3: Under Limit

- Configure `max: 5`
- Declare 2 operations
- Expected: Both execute successfully

Test Case 4: Unlimited

- Configure `max: -1`
- Declare any count
- Expected: All execute (with warning)

### 6.2 Staged Mode Semantics

**Feature Identifier**: Preview Mode Execution  
**Configuration**: `staged` parameter (global or type-specific)  
**Visual Indicator**: 🎭 emoji  
**Scope**: All safe output types

**Normative Requirements**:

**Requirement SM1**: In staged mode, implementations MUST NOT invoke GitHub API write methods. Read operations for validation are permitted.

**Requirement SM2**: Implementations MUST generate preview summaries containing:

- Operation type and count
- Complete operation details (all fields)
- Formatted representation of content
- Clear indication of preview-only status

**Requirement SM3**: ALL staged mode messages MUST include 🎭 emoji in headings for consistent visual identification.

**Requirement SM4**: Preview format MUST follow this structure:

```markdown
## 🎭 Staged Mode: <Type> Preview

The following <N> <type> operation(s) would be performed if staged mode was disabled:

<Per-operation details>

---
**Preview Summary**: <N> operations previewed. No GitHub resources were created.
```

**Requirement SM5**: Type-specific `staged` settings MUST override global settings according to inheritance rules.

**Conformance Verification**:

Test Case 1: Global Staged

- Configure global `staged: true`
- Declare operations of multiple types
- Expected: All types previewed

Test Case 2: Type-Specific Override

- Configure global `staged: false`, type `staged: true`
- Expected: Type previewed, others execute

Test Case 3: Preview Content

- Enable staged mode
- Declare operation with all fields
- Expected: Preview shows all fields with proper formatting

### 6.3 Footer Attribution Semantics

**Feature Identifier**: AI Attribution Messages  
**Configuration**: `footer` parameter (global or type-specific)  
**Scope**: Content-creating types (issues, discussions, PRs, comments)

**Normative Requirements**:

**Requirement FA1**: Footers MUST be appended to content body, never prepended or inserted mid-content.

**Requirement FA2**: Footers MUST be separated from user content by horizontal rule (`---`).

**Requirement FA3**: Footer MUST include workflow name and clickable run URL.

**Requirement FA4**: When workflow triggered by specific item, footer SHOULD include context reference matching trigger type:

- Issue trigger: `for #<number>`
- PR trigger: `for #<number>`
- Discussion trigger: `for discussion #<number>`

**Requirement FA5**: Installation instructions are OPTIONAL but RECOMMENDED when:

- Workflow source is known and public
- Workflow is intended for reuse

**Requirement FA6**: When `footer: false`, implementations MUST NOT append ANY attribution content.

**Requirement FA7**: Type-specific `footer` settings MUST override global settings.

**Requirement FA8**: Outside a native Claim execution, when both
`GH_AW_WORK_QUEUE_WORK_ID` and `GH_AW_WORK_QUEUE_CLAIM_ID` are nonblank
(nonempty after trimming surrounding whitespace),
implementations MUST append one queue-attribution line to the footer in the
following form:

> Work `<work_id>` · Claim `<claim_id>`

The identifiers MUST be rendered as inert code spans.

**Requirement FA9**: During a native Claim execution, the trusted Claim identity
MUST take precedence over `GH_AW_WORK_QUEUE_WORK_ID` and
`GH_AW_WORK_QUEUE_CLAIM_ID`. Environment values MUST NOT replace or supplement
the native Work and Claim identifiers.

**Requirement FA10**: Implementations MUST emit queue attribution only when both
Work and Claim identifiers are nonblank. If either identifier is empty,
whitespace-only, or unset, implementations MUST omit the queue-attribution line.

**Requirement FA11**: Queue attribution MUST remain subject to FA6. When
`footer: false`, implementations MUST NOT emit Work or Claim attribution,
regardless of native Claim state or environment variables.

**Footer Template Specification**:

```markdown
---
> AI generated by [<workflow_name>](<run_url>)[<context>]
[>
> To add this workflow in your repository, run `gh aw add <source_path>`. See [usage guide](<docs_url>).]
```

Where:

- `<workflow_name>`: From frontmatter `name:` or derived from filename
- `<run_url>`: `https://github.com/<owner>/<repo>/actions/runs/<run_id>`
- `<context>`: Optional: `for #<N>` or `for discussion #<N>`
- `<source_path>`: `<owner>/<repo>/<path>@<ref>`
- `<docs_url>`: Documentation URL (typically project docs)

**Conformance Verification**:

Test Case 1: Footer Enabled

- Configure `footer: true`
- Create issue
- Expected: Issue body contains footer with all required elements

Test Case 2: Footer Disabled

- Configure `footer: false`
- Create issue
- Expected: Issue body contains only user content, no footer

Test Case 3: Context Inclusion

- Configure `footer: true`
- Trigger workflow from issue #42
- Create comment
- Expected: Footer includes "for #42"

Test Case 4: Driver-Bound Queue Fallback

- Execute outside a native Claim context.
- Set both `GH_AW_WORK_QUEUE_WORK_ID` and `GH_AW_WORK_QUEUE_CLAIM_ID`.
- Expected: The footer contains exactly one inert `Work`/`Claim` attribution line.

Test Case 5: Native Claim Precedence

- Execute inside a native Claim context while setting different environment
  Work and Claim identifiers.
- Expected: The footer contains only the trusted native Claim identity.

Test Case 6: Incomplete Queue Identity

- Set only one of the two queue environment variables, or set the other to
  whitespace only.
- Expected: No queue-attribution line is emitted.

Test Case 7: Disabled Footer

- Set both queue environment variables and configure `footer: false`.
- Expected: No footer or queue attribution is emitted.

### 6.4 Content Sanitization Semantics

**Feature Identifier**: Input Security Transformation  
**Scope**: All text fields in all safe output types

**Normative Requirements**:

**Requirement CS1**: ALL user-provided text content MUST undergo sanitization before GitHub API invocation.

**Requirement CS2**: Sanitization MUST apply transformations in this order:

1. Unicode normalization
2. Protocol filtering
3. Domain filtering under the configured URL policy
4. Command neutralization
5. Mention filtering
6. Markdown safety
7. Truncation

**Requirement CS3**: Sanitization MUST be idempotent: `sanitize(sanitize(content)) === sanitize(content)`

#### Runtime secret publication boundary

The shared setup runtime in `actions/setup/js/redact_secrets.cjs` is the
common credential-matching implementation for covered safe-output reports,
manifests, session artifacts, step summaries, and diagnostics, including Pi
provider errors. Consumers MUST reuse it rather than implement separate
provider-token matching. Adapters MAY collect context-specific secrets and
masks or handle structured representations while using the shared matcher.

The boundary MUST combine available configured secret values, runtime
`::add-mask::` values, and recognized credential patterns before replacing
overlapping spans. It MUST match supported escaped forms and redact before
serialization or truncation can fragment a credential. GitHub App installation
tokens MUST be treated as opaque, variable-length values; both classic `ghs_`
tokens and stateless forms containing dots, underscores, and hyphens are
covered. A step-summary redaction failure MUST withhold the summary content
without exposing the failing value. Durable-session screening MUST refuse
recognized credentials rather than persist corrupted redacted state.

These are publication controls, not proof that arbitrary content is secret-free.
Unknown values or encodings, third-party actions, custom jobs, direct writes,
and unrelated network or log channels remain outside this boundary. Existing
artifact upload gates, content sanitization, and authorization remain independent.
Regression evidence is in `redact_secrets.test.cjs`,
`diagnostic_sanitization.test.cjs`, `pi_provider_error.test.cjs`,
`durable_files.test.cjs`, `unified_session_payload.test.cjs`, and
`pi_session_redaction.test.cjs` under `actions/setup/js/`.

#### Email autolink neutralization

Sanitization MUST neutralize bare email addresses and angle-bracketed
GitHub-Flavored Markdown email autolinks by replacing the `@` separator with
`(at)`. This requirement applies regardless of mention-mode configuration,
including collaborator aliases and deferred mention processing.

The neutralized result MUST remain inert when subsequently parsed or rendered
as Markdown. This requirement applies even when the email domain is included
in the configured domain allowlist.

The email-autolink transformation MUST NOT modify an `@` occurring within an
otherwise allowed HTTPS destination. When the configured URL policy is
`allowed-or-code-region`, email examples in inline or fenced code regions MUST
be preserved; surrounding prose remains subject to neutralization. Under the
default `allowed-only` policy, code regions remain subject to sanitization.
Sanitization MUST remain idempotent after this transformation.

#### Issue-body tree provenance and coarse redaction

The issue publication AST records optional `agentTainted` provenance on report,
footer, block, and inline nodes. `true` identifies agent-origin content; `false`
identifies framework-origin structure or metadata. Missing provenance MUST be
treated as agent-tainted. The flag describes the node itself, not its descendants:
a framework-owned `details` wrapper can contain agent-tainted paragraphs.

Only trusted builders MAY assign framework provenance. Agent body text, including
HTML comments or JSON containing `agentTainted: false`, MUST NOT set node provenance.
The attributed issue builder parses agent content separately and inserts typed
blocks into the framework template. Agent delimiters cannot close framework
wrappers or consume the generated footer. Normalization MUST retain provenance and
MUST NOT merge inline nodes across provenance boundaries.
Serialization MUST assemble complete adjacent text or code runs before applying
secret redaction, including runs already merged during normalization and singleton
runs. It MUST also detect secrets reconstructed across inline formatting
containers without mutating the AST or discarding unrelated formatting.
Redacting incomplete prefixes can hide a registered secret from subsequent
matching and expose its suffix. Complete-run normalization and redaction MUST
precede escaping and code-fence selection, regardless of provenance.

Before concretizing a report tree to publication strings, the renderer MUST
assert that the tree passed the rendering redaction stage and contains no
remaining secret-tainted strings. `redactReportForRendering` prepares a fresh tree;
`assertRedactedReport` requires its private, non-serializable redaction proof and
checks every string, including nested metadata keys and values, encoded forms,
and reconstructed inline runs. Normalization alone, copied proof fields, or
framework provenance MUST NOT satisfy this assertion. The assertion MUST recheck
current masks, rather than trust a stale proof after mutation or mask changes.
The concrete title and body MUST also be checked before returning, so escaping
or formatting cannot introduce a publishable secret. Failures MUST prevent
publication and MUST NOT include the rejected content in their error messages.

Secret-tainted string safety is distinct from agent-origin provenance: benign
agent text MAY survive redaction without being relabeled as framework-origin.
The mandatory rendering redaction stage does not require an optional coarse
content policy.

##### Automatic publication size redaction

Issue-body AST publication and comment/review body fitting MUST measure the
concrete rendered body, including escaping, code fences, attribution, and metadata,
against the destination limit. The runtime measures string length in UTF-16 code
units, with a 65,536-unit cap for GitHub issue and comment bodies; review summaries
retain its conservative 65,000-unit limit. Supported issue creation, comment, and review tools accept
bounded source bodies up to 524,288 units for this fitting stage. Mention and
link quotas MUST still apply before size redaction; removing text MUST NOT bypass
these constraints.

On overflow, `renderSizedReport` replaces large wholly agent-origin subtrees with
the framework notice `Content redacted to fit size limit.` Mixed-origin containers
MUST retain framework labels and traverse their agent slots instead. Adjacent
replacement notices MAY be coalesced. The final concrete length MUST be checked;
an estimated source size alone MUST NOT establish that a body fits. Existing
Markdown strings that already fit MUST remain unchanged by the size-fitting helper.

Markers, closing references, expiration, complete generated/configured footers,
and footer diagnostics MUST NOT be sliced, ellipsized, or omitted to make space.
Trusted builders MAY set `sizeProtected: true` on diagnostic subtrees embedded in
the main body. Normalization MUST retain this flag and MUST NOT merge protected
inline strings with unprotected siblings. Raw Markdown or JSON MUST NOT assign
this flag. Size protection MUST NOT bypass secret redaction, mandatory rendering
assertions, or an explicit coarse security policy.

Structured payloads MUST use the atomic `structured_data` AST node. Valid `json`
code fences are parsed into this node; invalid JSON examples remain literal code
blocks. Size redaction MAY replace an entire agent-origin structured payload, but
MUST NOT truncate its serialized JSON, alter selected fields to make space, or
leave unbalanced fences. JSON metadata uses the distinct protected `json_marker`
node, not a size-redactable structured payload.

After replacement, the tree MUST pass the normal redaction/proof assertions before
serialization. Protected-frame overflow MUST fail explicitly before an API write,
without publishing a clipped footer or reporting success. Review fallback
excerpts MUST likewise reserve their complete configured footers; fitting a
fallback MUST NOT truncate the review's original attribution or caller marker.

##### Explicit coarse content policies

Agent-authored missing-tool, missing-data, no-op, and incomplete-report diagnostics
in generated footers MUST remain tainted. Their framework section labels,
attribution, expiration, and metadata retain independent framework provenance.
Issue builders MUST reject wrappers that prevent typed content slots from being
consumed, including paired code-fence wrappers, rather than publish placeholder
text or silently lose agent content.

The runtime helper `redactReport(report, shouldRedact)` applies an additional,
trusted-code policy to normalized block and inline nodes. A selected agent block
is replaced by a framework-generated `Content redacted.` paragraph, removing the
entire subtree. An inline match removes its containing agent paragraph, heading,
task, or table instead of leaving broken Markdown fragments. Framework nodes are
not policy candidates, and mixed-origin subtrees MUST NOT be replaced wholesale.
Their children are traversed instead; tainted inline slots in framework or
mixed-origin paragraphs receive an inline notice without removing framework labels.
When a descendant matches inside a wholly agent-origin inline container, that
container MUST become a plain notice too. For example, selecting an agent link's
label MUST remove the link destination rather than leave a link around the notice.
Mixed-origin inline containers are traversed instead, preserving framework
descendants.
Consecutive selected inline siblings produce one notice per matching run, but the
policy MUST still be evaluated for every candidate. Framework content or an
unmatched sibling separates runs. The transform includes preamble and footer
nodes and does not mutate the input.

The report node's `agentTainted` flag also describes its title. A tainted title,
including one with missing provenance, is offered to the same predicate as a
normalized `{type: "text", value: title, agentTainted: true}` node. A selected title
becomes the fixed `Content redacted.` title, and the report node is marked
framework-origin so repeated redaction does not revisit it. Child provenance
remains independent and unchanged. Framework titles and unmatched tainted titles
are retained; ordinary title sanitization and secret redaction still apply.

`buildIssueReport` and `buildIssueBodyReport` accept this predicate as the optional
`redact` builder option. This is an internal runtime API, not an agent tool field
or a workflow frontmatter option. Without a predicate, mandatory secret redaction
and automatic size fitting still apply. Framework provenance MUST NOT bypass
secret redaction, node validation, URL validation, or rendering escapes.

##### HTML and code fidelity

Issue-report text MUST remain literal, escaped text rather than raw HTML.
Markdown inline code and fenced code MUST become typed code nodes; angle
brackets and XML-comment examples inside them MUST NOT become presentation
elements or metadata. Backtick runs without an exact matching closer MUST remain
literal, and a backtick fence's info string MUST NOT contain backticks.
Code nodes remain subject to secret redaction, Unicode hardening, and the
configured URL policy; preserving code syntax MUST NOT exempt their contents
from these controls.

The report importer MAY translate a complete, single-line `<img>` token into
the typed `image` node. Its only supported attributes are `src`, `alt`, `width`,
`height`, and `align`, without duplicates. The source MUST be a validated HTTPS
URL without credentials, on a hostname accepted by the configured domain policy.
Renderable images MUST NOT use the URL-policy exception for code regions,
even when `allowed-or-code-region` is configured and their attributes contain
backticks; renderable destinations follow the same domain restrictions as
`allowed-only`. The shared image-node
normalizer MUST enforce this policy for HTML imports, Markdown images, and
directly constructed AST images, regardless of provenance. Data URIs MUST be
rejected, including encoded variants; only canonical HTTPS sources are valid.
Markdown links, angle-bracket autolinks, and bare HTTPS links imported as
renderable nodes MUST also recheck domain policy, rather than rely on upstream
code-region classification.
Width and height MUST be
integer pixel dimensions from 1 through 10,000; alignment MUST be `left`, `right`,
or `center`. Unsupported, malformed, or disallowed HTML MUST remain visible,
escaped text with prose URL filtering, not be passed through as raw HTML.
Quoted attribute boundaries MUST be preserved before entity decoding, including
decimal and hexadecimal quote entities. Decoded attribute values remain subject
to normalization, domain policy, and secret redaction without being reparsed as
additional attributes. Indented fences MUST use the same opening-fence rule
during paragraph collection and code-block parsing.

Images without layout fields retain Markdown image serialization. Images with
layout fields MUST serialize only validated attributes, with HTML-attribute
escaping for both URL and alt text. Attribute values MUST NOT introduce HTML,
mentions, table delimiters, template structure, or framework provenance.
Image-only lines and standalone subscript delimiters in multi-line paragraphs
MUST remain in Markdown inline context,
so subsequent code cannot become raw HTML through CommonMark HTML-block parsing.
Adjacent generated code delimiters MUST NOT merge into a different backtick run.
Markdown delimiter matching, URL punctuation trimming, and hidden link-title
neutralization MUST avoid repeated full-suffix scans on malformed input.
These protections MUST apply before publication-size fitting, including at the
sanitizer's maximum input length.
Imported images retain the source's agent taint and remain subject to ordinary
secret redaction, coarse content policies, rendering assertions, and concrete
publication-size fitting. These rules do not introduce a raw-HTML AST node.

Community reports motivating this separation fall into three clusters:

| Cluster | Reports | Boundary |
| --- | --- | --- |
| Overly strict URL filtering | [#17513](https://github.com/github/gh-aw/issues/17513), [#33970](https://github.com/github/gh-aw/issues/33970) | Readable citations versus URL-based exfiltration; this AST support does not relax the configured URL policy. |
| HTML and code fidelity | [#18829](https://github.com/github/gh-aw/issues/18829), [#29009](https://github.com/github/gh-aw/issues/29009) | Literal code, typed presentation elements, and arbitrary HTML require different handling; provenance does not enable raw HTML nodes. |
| Hidden metadata loss | [#18992](https://github.com/github/gh-aw/issues/18992), [#67174](https://github.com/github/gh-aw/issues/67174) | Agent payloads remain distinct from framework markers; typed metadata does not grant agent comments framework trust. |

**Detailed Transformation Specifications**:

**Transformation T1: Unicode Normalization**

Requirements:

- Apply NFC (Canonical Decomposition + Canonical Composition)
- Remove zero-width characters: U+200B, U+200C, U+200D, U+FEFF
- Remove control characters: U+0000-U+001F, U+007F
- EXCEPT: Preserve U+000A (LF), U+000D (CR), U+0009 (TAB)

**Transformation T2: Protocol Filtering**

In regions covered by the URL policy, the sanitizer removes URL authority
userinfo, redacts non-HTTPS `scheme://` URLs and the targeted single-colon
schemes `data:`, `javascript:`, `vbscript:`, `about:`, `mailto:`, `tel:`, and
`magnet:`, and normalizes encoded colons before protocol checks. HTTPS
destinations remain subject to T3.

##### URL redaction

**Transformation T3: Domain Filtering**

The default `allowed-only` policy MUST apply URL filtering to prose, inline code,
and fenced code. `allowed-or-code-region` MUST apply it to non-code regions,
but preserves URLs in inline and fenced code, including suggestion blocks.
Other sanitization, including secret redaction, remains applicable to code.

In covered regions, implementations MUST filter HTTPS, protocol-relative, and
scheme-less `www.` URL candidates, including Markdown links and images, HTML
image sources, and bare autolinks. Protocol-relative candidates include
recognized slash and backslash separator variants; separators inside an
absolute URL path are not independent URL starts. Userinfo MUST be removed
before authorization, using the actual host rather than the apparent host
before `@`. Ignorable tab, CR, and LF in an authority MUST NOT enable host
spoofing or cause a subsequent URL to escape inspection.

The comparison MUST use the parsed, case-normalized candidate hostname, including
percent-encoded and internationalized hostnames. Configured non-IPv6 entries are
trimmed and lowercased, not URL-decoded or IDNA-converted; authors must configure
internationalized domains in their parsed ASCII form. Bracketed IPv6 literals MUST
be compared in canonical form on both sides, including expanded and IPv4-mapped
spellings. Ports do not change hostname authorization. Unparseable candidates
and ambiguous backslashes in an authority MUST NOT be authorized as a trusted
host. An allowed URL retains its original destination text except for userinfo
removal or protocol-relative separator normalization.

Disallowed destinations MUST lose their path, query, fragment, and credentials,
and be replaced by a non-linking marker. A parseable host is represented as
`(sanitized-host/redacted)`; invalid hosts use `(redacted)` or, for an
unparseable protocol-relative candidate, `[redacted-url]`. The displayed host
is sanitized and truncated, and a leading `www.` is neutralized to avoid a new
autolink. Surrounding Markdown delimiters, adjacent URLs, labels, HTML
attribute boundaries, and prose punctuation MUST remain available for
independent processing; balanced parentheses in a URL path remain part of the
destination. Allowed URLs and adjacent text MUST NOT be swallowed by a
different URL's authority or redaction.

For example, with only `github.com` allowed, `[image](https://[2001:db8::1]/p?secret=value)`
becomes `[image]((2001db81/redacted))`; the path and query are not retained.
An equivalent protocol-relative destination is subject to the same policy.

The sanitizer collects redacted hostname or protocol tokens for its redacted-URL
log; callers that write it use `/tmp/gh-aw/redacted-urls.log` by default. This
log is not a record of URL paths, queries, or credentials.
This content transformation is not network firewall enforcement or a guarantee
that a permitted host, its redirects, or its content are trustworthy.

Conformance evidence includes `actions/setup/js/sanitize_content.test.cjs` and
`actions/setup/js/sanitize_content_url_boundaries.test.cjs`, covering IPv6
canonicalization, userinfo, neighboring URLs, Markdown and HTML boundaries,
and redaction markers.

**Transformation T4: Command Neutralization**

Requirements:

- Detect slash commands at content start: `^/[a-zA-Z0-9_-]+`
- Escape slash: `/command` becomes `\/command`
- Preserve commands in code blocks

**Transformation T5: Mention Filtering**

Requirements:

- Ingestion MUST preserve mentions for mention-aware output types without performing allowlist lookups.
- The trusted safe-output processor MUST detect @mentions: `@[a-zA-Z0-9_-]+`
- Check each mention against the resolved allowed-aliases list
- Neutralize unauthorized mentions before publication
- Preserve mentions in code blocks

**Ingestion credential requirements**:

- Ingestion MUST use only the default GitHub Actions context and MUST NOT resolve collaborators, comment authors, or team membership. It MUST preserve mention candidates for the trusted safe-output processor to filter before any write operation.
- Mention resolution MUST run in the trusted `safe_outputs` job. Its lookup token MUST come only from `safe-outputs.mentions.github-app`, then `safe-outputs.mentions.github-token`, then `github.token`; it MUST NOT inherit `safe-outputs.github-token`, `safe-outputs.github-app`, per-output credentials, or `GH_AW_GITHUB_TOKEN`.
- When `safe-outputs.mentions.github-app` is configured, the compiler MUST mint its dedicated installation token in `safe_outputs` before **Process Safe Outputs**. The token MUST use the configured installation owner and repository scope, request `issues: read` whenever `add-comment` is enabled, and request `members: read` when `mentions.allowed-teams` is configured. Explicit permission overrides MAY select only `read` or `none`; the compiler MUST reject `write` and other levels.
- With `ignore-if-missing: true`, missing app credentials MUST skip minting and mention resolution MUST fall back to `safe-outputs.mentions.github-token`, then `github.token`. Mention credentials MUST NOT change downstream safe-output write credentials.
- Allowed team members' raw `@login` mentions MUST remain unmodified during untrusted ingestion and MUST be filtered in the trusted safe-output processor before publication.
- A mention token referencing `steps.<id>.outputs.*` MUST be produced by an earlier step in the `safe_outputs` job.
- Mention credentials MUST NOT be serialized into agent-visible validation or handler configuration.
- Compiler debug logging SHOULD identify the mention-resolution token source without logging credential values or token expressions.

**Transformation T6: Markdown Safety**

Requirements:

- Remove XML comments: `<!-- ... -->`
- Balance code fences: Ensure all ``` blocks properly closed
- Convert unsafe XML tags to text representation

**Transformation T7: Truncation**

Requirements:

- Default max length: 524,288 characters
- Truncate at character boundary (not mid-multibyte character)
- Append truncation notice: `\n\n[Content truncated at character limit]`

**Conformance Verification**:

Test Case 1: Protocol Filtering

- Input: `javascript:alert(1)`
- Expected: `(redacted)`

Test Case 2: Domain Filtering

- Config: `allowed-domains: [github.com]`
- Input: `https://github.com/x https://evil.com/y`
- Expected: `https://github.com/x (evil.com/redacted)`

Test Case 3: Command Neutralization

- Input: `/close this issue`
- Expected: `\/close this issue`

Test Case 4: Mention Filtering

- Config: `allowed-aliases: [copilot]`
- Input: `@copilot @attacker`
- Expected: `@copilot @ attacker`

---

## 7. Safe Output Type Definitions

This section provides complete normative definitions for all safe output types. Each definition includes tool schema, operational semantics, configuration parameters, and security requirements.

:::caution[Experimental]
Issue-intent metadata (`rationale`, `confidence`, `suggest`) and the per-type `issue-intent` configuration toggle are experimental and disabled by default. Set `issue-intent: true` on a supported safe output to opt in; the compiler emits an experimental-feature warning. Their schema and runtime behavior may change without notice.
:::

### 7.0 Schema and Agent Sync Requirements

When a safe-output MCP tool schema changes (new required field, removed field, renamed field, or semantic contract change), the same pull request **MUST** update:

1. This Section 7 type definition and JSON schema snippet.
2. The corresponding handler contract in both Go and JavaScript runtime paths, if both runtimes support the type.
3. Agent-facing prompt/tool examples that rely on the changed fields.
4. Outcome-evaluation mappings when the change affects evaluable state or identifiers.

Schema-only updates without matching agent/runtime sync updates **MUST NOT** be considered conformant.

### 7.0.1 Wildcard Target Requirements Metadata

Safe-outputs MCP tool schemas MAY declare `x-safe-outputs-target-requirements` in the tool JSON schema definition to define required runtime identifiers when workflow configuration uses wildcard targeting.

When a safe-output type is configured with `target: "*"`, the MCP gateway MUST validate requests against `x-safe-outputs-target-requirements["*"]` before recording or executing intent.

For `x-safe-outputs-target-requirements["*"]`:

- `primary` SHALL identify the canonical target identifier field used in diagnostics and documentation; validation still requires at least one non-empty field listed in `anyOf`.
- `anyOf` SHALL enumerate accepted input field names; at least one listed field MUST be present with a non-empty value.
- If no listed `anyOf` field is present, the request MUST be rejected with an MCP validation error.
- When `target` is not `"*"`, implementations MUST follow each type's normal **Operational Semantics** context resolution behavior; this metadata MUST NOT add additional required runtime identifier fields.

### 7.0.2 Handler Function Cross-References

The following table defines the exact `createHandlers()` function used for each safe output type defined in §7:

| Safe Output Type | Handler Function in `actions/setup/js/safe_outputs_handlers.cjs` |
|---|---|
| `create_issue` | `createIssueHandler` |
| `add_comment` | `addCommentHandler` |
| `create_pull_request` | `createPullRequestHandler` |
| `noop` | `defaultHandler("noop")` |
| `comment_memory` | `defaultHandler("comment_memory")` |
| `update_issue` | `updateIssueHandler` |
| `create_issue_artifact` | `createIssueArtifactHandler` |
| `close_issue` | `defaultHandler("close_issue")` |
| `link_sub_issue` | `defaultHandler("link_sub_issue")` |
| `create_discussion` | `defaultHandler("create_discussion")` |
| `update_discussion` | `defaultHandler("update_discussion")` |
| `close_discussion` | `defaultHandler("close_discussion")` |
| `update_pull_request` | `updatePullRequestHandler` |
| `close_pull_request` | `defaultHandler("close_pull_request")` |
| `approve_workflow_run` | `approve_workflow_run.cjs` (`main`) |
| `merge_pull_request` | `defaultHandler("merge_pull_request")` |
| `mark_pull_request_as_ready_for_review` | `defaultHandler("mark_pull_request_as_ready_for_review")` |
| `push_to_pull_request_branch` | `pushToPullRequestBranchHandler` |
| `push_repo_memory` | `pushRepoMemoryHandler` |
| `create_pull_request_review_comment` | `createPullRequestReviewCommentHandler` |
| `submit_pull_request_review` | `submitPullRequestReviewHandler` |
| `dismiss_pull_request_review` | `dismissPullRequestReviewHandler` |
| `resolve_pull_request_review_thread` | `defaultHandler("resolve_pull_request_review_thread")` |
| `reply_to_pull_request_review_comment` | `defaultHandler("reply_to_pull_request_review_comment")` |
| `add_labels` | `defaultHandler("add_labels")` |
| `remove_labels` | `defaultHandler("remove_labels")` |
| `add_reviewer` | `defaultHandler("add_reviewer")` |
| `assign_milestone` | `defaultHandler("assign_milestone")` |
| `assign_to_agent` | `defaultHandler("assign_to_agent")` |
| `assign_to_user` | `defaultHandler("assign_to_user")` |
| `unassign_from_user` | `defaultHandler("unassign_from_user")` |
| `hide_comment` | `defaultHandler("hide_comment")` |
| `create_project` | `createProjectHandler` |
| `update_project` | `defaultHandler("update_project")` |
| `create_project_status_update` | `defaultHandler("create_project_status_update")` |
| `update_release` | `defaultHandler("update_release")` |
| `upload_asset` | `uploadAssetHandler` |
| `upload_artifact` | `uploadArtifactHandler` |
| `dispatch_workflow` | `defaultHandler("dispatch_workflow")` |
| `create_code_scanning_alert` | `defaultHandler("create_code_scanning_alert")` |
| `autofix_code_scanning_alert` | `defaultHandler("autofix_code_scanning_alert")` |
| `create_check_run` | `defaultHandler("create_check_run")` |
| `create_agent_session` | `defaultHandler("create_agent_session")` |
| `report_missing_tool` | `defaultHandler("report_missing_tool")` |
| `report_missing_data` | `defaultHandler("report_missing_data")` |
| `report_incomplete` | `defaultHandler("report_incomplete")` |

### 7.0.3 Declared Field Payload Construction

The MCP Gateway and Safe Output Processor MUST construct downstream safe-output payloads only from the `type` field and fields declared by the applicable MCP schema, built-in validation configuration, or custom safe-job configuration. Agent-supplied fields that are not declared by that contract MUST NOT be forwarded to handlers, privileged jobs, or API clients.

If an optional advisory or enrichment field is declared with `x-strip-on-error: true`, implementations MAY omit that field from the normalized downstream payload when the field is invalid. Implementations MUST NOT use stripped fields for authorization, target selection, transport metadata, or other privileged decisions.

Fields used for privileged transport metadata, including patch anchoring and upload asset file metadata, MUST be derived by trusted workflow steps or privileged processors rather than accepted from agent-controlled NDJSON.

### 7.0.4 Dependency and Batch Processing Semantics

**Requirement DSB1 (Eligible Review Prerequisites):** Implementations MUST permit `submit_pull_request_review` and `create_pull_request_review_comment` outputs to serve as `depends-on` prerequisites.

**Requirement DSB2 (Review Buffer Drain):** Implementations MUST drain and finalize the applicable buffered review batch before releasing outputs that depend on it, except for the review submission that publishes its own buffered comments.

**Requirement DSB3 (Publication-Based Success):** Buffering MUST NOT establish prerequisite success; success requires confirmed publication. A review submission MAY include its own buffered comment prerequisites in the same publication, but MUST NOT treat them as published before that publication succeeds. Failed, skipped, staged, queued, or otherwise unconfirmed outputs MUST NOT establish prerequisite success. Unsupported or delegated outputs, including custom jobs and standalone steps, MUST NOT establish prerequisite success.

**Requirement DSB4 (Deferred-Dependent Retry):** Newly eligible deferred dependents MUST be retried without replaying completed handlers. Implementations MUST finalize newly buffered batches, including batches created by in-place retries, before releasing their dependents. Retries MUST be bounded and contingent on resolution progress; unresolved prerequisites MUST fail closed.

**Requirement DSB5 (Single Explicit Review Submission):** Implementations MUST preserve at most one explicit `submit_pull_request_review` per pull request per run across drained batches.

**Requirement RFS-001 (Opt-In Fresh Snapshot):** The `create_pull_request_review_comment` and `submit_pull_request_review` handlers MAY support a `require-fresh-snapshot` configuration parameter. Its default value MUST be `false`. When `false`, existing review buffering, attribution, publication, retry, and duplicate behavior MUST remain unchanged.

**Requirement RFS-002 (Event-Derived Snapshot Binding):** When `require-fresh-snapshot` is `true`, the implementation MUST bind the expected pull request repository, pull request number, head SHA, and base SHA to the trusted triggering `pull_request` or `pull_request_target` event. It MUST validate that the resolved target pull request and repository match that binding. If the required event-derived state is missing or invalid, the review MUST fail closed.

**Requirement RFS-003 (Commit-ID Consistency):** When `require-fresh-snapshot` is `true`, every `commit-id` explicitly supplied by either review handler MUST match the event-derived expected head SHA. A conflicting `commit-id` MUST cause the review item to fail closed and MUST NOT be published.

**Requirement RFS-004 (Last Read Before Publication):** Immediately before every review publication attempt, including retries and pending-review submission, the implementation MUST reread the target pull request with cache bypass or equivalent no-cache semantics. It MUST verify that both its head SHA and base SHA equal the bound expected values and that a pull request that was open at trigger time remains open.

**Requirement RFS-005 (Stale Snapshot Outcome):** If the last-read pull request is closed and was open at trigger time, or its head or base SHA differs from the bound values, the implementation MUST skip publication with the `stale_review_snapshot` outcome. It MUST NOT publish the buffered comments or review for that snapshot.

**Requirement RFS-006 (Invalid Snapshot State):** If the last-read pull request or its required head/base state is missing, malformed, or otherwise unverifiable, the implementation MUST fail closed and MUST NOT publish the review.

**Requirement RFS-007 (Bounded Duplicate Detection):** When `require-fresh-snapshot` is `true`, before publication the implementation MUST inspect at most ten pages of existing reviews. A review MAY be treated as a duplicate only when all of the following are true: its state is one of `APPROVED`, `CHANGES_REQUESTED`, `COMMENTED`, or `DISMISSED`; `submitted_at` exists; its `commit_id` equals the bound expected head SHA; its workflow/snapshot marker equals the current marker; and its reviewer identity equals the authenticated publishing identity. If a candidate meets the other conditions but the authenticated publishing identity is unavailable, the implementation MUST fail closed instead of publishing or inferring identity from the candidate's account type.

**Requirement RFS-008 (Duplicate Outcome):** A review satisfying Requirement RFS-007 MUST be skipped with the `duplicate_review_snapshot` outcome. Reviews that are failed, incomplete, pending, lack the required marker, have a different commit, or have a reviewer other than the known publishing identity MUST NOT block retry or publication subject to the other requirements of this specification.

**Requirement RFS-009 (Marker Integrity):** The workflow/snapshot marker MUST be derived from the current workflow and bound snapshot and MUST be included in duplicate detection. The implementation MUST sanitize agent-supplied lookalike markers and MUST append the trusted marker only if the review is complete and the marker fits without removing content. A review with a summary or inline comment redacted to fit the body limit MUST NOT receive the marker. This requirement applies equally to reviews containing only buffered inline comments and to reviews with an explicit summary body.

**Requirement RFS-010 (Non-Atomic Publication):** Implementations MUST NOT represent the fresh-snapshot check and GitHub review publication as an atomic check-and-write operation. Because GitHub does not provide such an atomic operation, conforming implementations MUST permit residual races in which concurrent publishers pass duplicate detection and both publish. The implementation MUST NOT claim an exactly-once guarantee from `require-fresh-snapshot`.

**Requirement RFS-011 (Completion Accounting):** The implementation MUST track completion independently per resolved review target, across all dependency-driven publication passes in the run. A review MUST NOT receive the marker unless every requested output for that target is successfully published in full by that pass. Collector-rejected outputs for that target, or rejected outputs that cannot be classified or assigned to a target, MUST withhold the marker without preventing publication of otherwise valid review outputs.

**Requirement RFS-012 (Agent Outcome):** A failed or explicitly incomplete agent run MUST NOT publish a snapshot-protected review. The compiler MUST reject `jobs.agent.continue-on-error: true` when snapshot freshness is required because that setting can mask a failed agent job.

### 7.1 Core Issue Operations

#### Type: create_issue

**Purpose**: Create GitHub issues for bug tracking, feature requests, or task management.

**Default Max**: 1
**Cross-Repository Support**: Yes (via `target-repo`)  
**Mandatory**: Yes (required for full conformance)

**MCP Tool Schema**:

```json
{
  "name": "create_issue",
  "description": "Create a new GitHub issue for tracking bugs, feature requests, or tasks. Compatibility: labels may be passed as an array or comma-separated string.",
  "inputSchema": {
    "type": "object",
    "required": ["title", "body"],
    "properties": {
      "title": {"type": "string", "description": "Issue title"},
      "body": {"type": "string", "description": "Issue description in Markdown"},
      "labels": {"type": ["array", "string"], "items": {"type": "string"}},
      "artifacts": {
        "type": "array",
        "items": {
          "type": "object",
          "required": ["name"],
          "oneOf": [{"required": ["body"]}, {"required": ["path"]}],
          "properties": {
            "type": {
              "type": "string",
              "enum": ["generic", "link", "plan", "embedded_html"],
              "default": "generic"
            },
            "name": {"type": "string", "minLength": 1, "pattern": ".*\\S.*"},
            "body": {"type": "string", "minLength": 1, "pattern": ".*\\S.*"},
            "path": {"type": "string", "minLength": 1, "pattern": "^/", "description": "Absolute literal path to a UTF-8 text file within the workspace or /tmp/gh-aw/agent, excluding sensitive publication sources; the MCP backend reads its content into body"}
          },
          "additionalProperties": false
        }
      },
      "fields": {
        "type": "array",
        "items": {
          "type": "object",
          "required": ["name", "value"],
          "properties": {
            "name": {"type": "string"},
            "value": {"type": ["string", "number"]}
          }
        }
      },
      "parent": {"type": ["number", "string"], "description": "Parent issue for sub-issues"},
      "planning_status": {"type": ["string", "integer"], "minLength": 1, "maxLength": 256, "pattern": ".*\\S.*", "minimum": 1, "maximum": 9007199254740991, "description": "Initial native issue planning status by name or positive integer ID"},
      "blocked_by": {
        "oneOf": [
          {"type": ["number", "string"]},
          {"type": "array", "items": {"type": ["number", "string"]}}
        ],
        "description": "Issue references that block the new issue: numbers, owner/repo#number, GitHub issue URLs, or temporary IDs"
      },
      "temporary_id": {
        "type": "string",
        "pattern": "^aw_[A-Za-z0-9]{3,8}$",
        "description": "Temporary ID for referencing before creation"
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Atomicity**: Pre-creation validation failure prevents issue creation. Dependency attachment after creation is best-effort and MUST NOT report the created issue as uncreated. Issue artifact failures after creation MUST retain the created issue's identity as specified below.
2. **Temporary ID Resolution**: References to temporary IDs in issue bodies MUST be recognized in ordinary Markdown form and in Markdown-escaped or partially escaped forms, including `#aw_track1`, `\#aw_track1`, `#aw\_track1`, and `\#aw\_track1`. Implementations MUST remove only backslash escapes immediately preceding `#` or `_` for lookup and replacement, then replace resolved references with the actual resource numbers. Unresolved references and malformed identifiers MUST remain unchanged. Implementations MUST require a complete valid identifier and MUST NOT replace a valid prefix within a longer or malformed identifier.
3. **Parent Linking**: When `parent` specified, tasklist entry added to parent issue.
4. **Label Validation**: Labels must exist in repository; non-existent labels cause failure.
4a. **Agent Label Filtering**: When `allowed-labels` is configured, each agent-supplied label MUST be evaluated independently against the configured exact names and simple glob patterns. Matching labels MUST be retained; unmatched labels MUST be logged and skipped. Creation MUST continue even when no agent labels match. Workflow and framework labels MUST remain unaffected. An empty list permits no agent labels; omission permits any. The same filtering MUST apply to staged previews.
5. **Issue Field Validation**: Field names/values must match configured repository issue fields; invalid values return actionable errors.
6. **Cross-Repository**: The effective issue repository MUST match the default `target-repo` or a pattern in `allowed-repos`.
7. **Temporary ID collision norm**: A temporary ID (`aw_*`) is workflow-run scoped and MUST map to exactly one created object. Reusing the same temporary ID for a different target object in the same run MUST be rejected as ambiguous (`E005`). Reuse that references the same previously-created object is allowed and MUST resolve deterministically to the first mapping.
8. **Blocked-By Resolution**: `blocked_by` accepts a single reference or an array. Numeric references (optionally prefixed with `#`) use the new issue's repository; qualified references, GitHub issue URLs, and temporary IDs retain the referenced repository. Duplicate references are removed using a case-folded repository/number key; this deduplication MUST NOT change case-sensitive authorization. Unresolved temporary IDs defer creation, except in staged mode where they are preview-only.
9. **Blocked-By Authorization**: All resolved blocker repositories MUST pass the handler repository policy before per-item mention lookups, issue creation, blocker reads, or dependency mutation. A disallowed blocker MUST reject the entire item without creating an issue or attaching any dependencies, including when mixed with permitted blockers.
10. **Blocked-By Attachment**: After issue creation, the handler reads each authorized blocker to obtain its issue ID and uses GitHub's native blocked-by dependency API on the newly created issue. Attachment failures MUST produce warnings and `blocked_by_errors` while retaining the successful creation result.
11. **Issue Artifacts**: Optional artifact requests MUST follow the schema, limits, sanitization, and partial-failure requirements below. They are distinct from blocked-by dependencies and GitHub Actions artifacts.
12. **Initial Planning Status**: Requirements CIS1–CIS4 below apply to the child issue and, when `draft: true` creates a grouping parent, to that new parent.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `max-issue-artifacts`: Integer attachment limit per issue (default: 10); non-positive values disable attachments
- `max-issue-artifact-size`: Positive integer bytes or human-friendly size per artifact body (default: `1mb`, 1048576 UTF-8 bytes)
- `title-prefix`: Prepend to titles
- `labels`: Auto-apply labels
- `assignees`: Auto-assign users/agents
- `expires`: Days until auto-close
- `group`: Group issues under parent
- `planning-status`: Default initial native status name or positive integer ID
- `allowed-statuses`: Optional allowlist of initial status names or positive integer IDs
- `draft`: When `true`, enforce Draft; when `false`, reject explicitly selected Draft. Requires main-workflow `features.draft-issues: true` when `true`.
- `close-older-issues`: Close previous workflow issues
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `allowed-labels`: Optional exact-name and simple-glob allowlist applied only to agent-supplied labels
- `footer`: Footer override
- `staged`: Staged mode override

**Security Requirements**:

- Title and body undergo full sanitization
- Label validation before creation
- Cross-repo validation of the new issue and every resolved blocker against the default target or allowed repository patterns, before API access
- Expires implemented via scheduled workflow (not client-side)

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue creation and modification

*GitHub App* (if using `safe-outputs.github-app` or `safe-outputs.create-issue.github-app` configuration):

- `issues: write` - Issue creation and modification  
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Both permission modes require the same write scopes
- GitHub App permissions provide access but MUST NOT bypass the handler repository policy

##### Initial Planning Status Requirements

**Requirement CIS1 (Selection and opt-in)**: The tool's `planning_status` overrides the configured `planning-status`, except that `draft: true` enforces Draft regardless of the tool selector. The compiler MUST reject a configured `planning-status` that conflicts with an explicit `draft` policy. The main workflow MUST enable `features.draft-issues: true` to select Draft or explicitly allow it by name. `draft: false` MUST reject a selected Draft. Without a selector or enforced Draft, the handler leaves the repository default unchanged; `draft: false` does not verify that default.

**Requirement CIS2 (Validation)**: Before creation, the handler MUST resolve the selector against the destination repository, enforce `allowed-statuses` against the resolved status, and accept only open categories (`backlog`, `planned`, `started`). Draft MUST belong to `backlog`. Missing, ambiguous, unsupported, or disallowed statuses MUST fail closed without a Backlog fallback. Selectors and allowlist IDs MUST be positive; native ID `0` is valid only for Draft in discovery and verification responses.

**Requirement CIS3 (Creation and verification)**: The resolved status name and preview API version MUST be included in the create request. The returned status ID, name, category, and open state MUST match before reporting success. If verification fails after creation, the handler MUST report the created issue identity and failure, rather than claim no issue was created.

**Requirement CIS4 (Grouping and staging)**: With `draft: true`, any newly created grouping parent MUST use and verify the same resolved Draft status. Existing or explicitly supplied parents MUST NOT be modified. A parent status verification failure MUST report the created parent and child rather than report success. Staged previews MUST validate selection without creating issues.

**Conformance Tests**:

| Requirement | Test ID | Reference coverage |
| --- | --- | --- |
| CIS1 | T-CIS-001 | `initial native planning status` Draft enforcement, feature opt-in, and `draft: false` tests in `actions/setup/js/create_issue.test.cjs` |
| CIS2 | T-CIS-002 | Allowlist, unavailable Draft, and invalid initial status tests in `actions/setup/js/create_issue.test.cjs` |
| CIS3 | T-CIS-003 | Draft creation and ignored-status partial failure tests in `actions/setup/js/create_issue.test.cjs` |
| CIS4 | T-CIS-004 | Group parent Draft verification and staged preview tests in `actions/setup/js/create_issue.test.cjs` |

##### Issue Artifact Requirements

1. **Input contract**: MCP `artifacts` MUST be an array of objects containing only `type`, `name`, `body`, and `path`. Each item MUST provide a non-empty name and exactly one of inline `body` or a non-empty absolute `path`. Inline bodies and loaded file content MUST be non-empty strings after trimming. Omitted `type` MUST normalize to `generic`; the other accepted formats are `plan`, `link`, and `embedded_html`. A `link` body contains a URL; an `embedded_html` body contains HTML source, not a binary upload. Recorded requests and the privileged `createIssue` helper MUST accept body-only artifacts.
2. **Count limit**: The compiler MUST emit `max_issue_artifacts` as an integer. The handler MUST reject arrays exceeding the configured per-issue limit before issue creation, including in staged mode. Zero or negative counts MUST disable attachments without disabling requests that omit artifacts or provide an empty array. The misspelled triple-s option MUST NOT be accepted as an alias.
3. **Body-size limit**: The compiler MUST normalize `max-issue-artifact-size` to integer bytes in `max_issue_artifact_size`. Human-friendly units `B`, `K`/`KB`/`KiB`, `M`/`MB`/`MiB`, `G`/`GB`/`GiB`, and `T`/`TB`/`TiB` MUST be case-insensitive and use multiples of 1024. Decimal quantities and whitespace around the quantity or unit MAY be used, but the result MUST be a positive whole-byte count within native-integer and JavaScript-safe-integer bounds.
4. **Content processing**: The handler MUST measure each body independently in UTF-8 bytes, not characters or combined upload size. Raw bodies and sanitized bodies with known temporary references resolved MUST fit before issue creation. The handler MUST sanitize artifact names and content and reject oversized content rather than silently truncate it. HTML artifacts MUST use the existing safe-output tag and attribute sanitizers across their entire content, preserving supported tags and converting unsupported tags to visible text. Their URL protocol and domain filtering MUST use `allowed-only` semantics regardless of workflow URL policy or backtick regions in HTML. It MUST check the final body again before attachment, including expansion of the new issue's temporary ID.
5. **Publication**: The handler MUST attach artifacts after issue creation with `POST /repos/{owner}/{repo}/issues/{issue_number}/artifacts`, API version `2026-03-10`, and the same authenticated client and authorized repository used for the issue. Artifact input MUST NOT be forwarded to the issue-creation endpoint. Artifact requests MUST bypass same-day comment grouping without bypassing issue deduplication. `issues: write` is sufficient; attachment MUST NOT introduce a separate credential.
6. **Preview and failure**: Staged mode MUST preview normalized artifacts without API writes. A post-creation attachment or final-size failure MUST retain the artifact error while continuing normal issue assignment and parent linking before reporting the existing issue's number and URL and the number of artifacts successfully attached. It MUST NOT delete the issue, recreate it, or imply that issue creation did not occur. Applied artifact metadata MUST contain a positive safe-integer `number` and a string `url` or `undefined`; malformed API metadata MUST fail explicitly.
7. **Custom jobs and types**: The custom-job `createIssue` helper MUST use its fixed defaults of 10 artifacts and 1048576 bytes per body, not inherit built-in frontmatter limits. Custom jobs remain responsible for sanitizing content and authorizing destinations. Shared types MUST distinguish path-capable MCP `IssueArtifactInput`, body-only `IssueArtifactBodyInput` for recorded requests and the privileged helper, normalized `IssueArtifact` with required format, and `CreatedIssueArtifact` metadata. The helper's `staged` result discriminator MUST distinguish preview requests from created resources.

##### Files and Paths

An issue artifact is a content record. The unprivileged safeoutputs MCP backend MUST support `artifacts[].path` and read the file into `body` before appending a request or changing issue deduplication state. It MUST validate artifact count and all input shapes before reading any file. Reads MUST resolve literal absolute paths within the workspace or `/tmp/gh-aw/agent`, reject symbolic links (including directory links), hard links, and non-regular files, and use bounded, descriptor-verified snapshots on the Linux workflow runtime. The shared file-upload source denylist MUST reject any `.git` path component, system directories, and HOME credential/config subtrees before reading, including when those locations overlap an allowed root. General temporary runtime files MUST NOT be accepted. Other platforms MUST fail closed. Raw bytes MUST fit `max-issue-artifact-size`; decoding MUST reject invalid UTF-8 and empty content. A failure MUST record no issue request.

The backend MUST replace `path` with the complete file `body` in the recorded request and MUST NOT echo file content in its tool response. The privileged issue processor MUST NOT open agent-supplied paths and MUST reject unresolved `path` properties. The agent does not need to load the file, separately upload it, or declare custom-job artifact transport. A pathname supplied as `body` MUST remain text; no shell variables or globs are expanded.

##### Issue and pull request artifact transport

The collector stages only PNG attachment bytes referenced by pull request artifacts in the dedicated `safe-outputs-pr-artifact-images` Actions artifact after secret redaction. Issue artifact bodies, PR report content, and other safe-output fields remain in the collected safe-output records. Staged image descriptors contain a reference, SHA-256 digest, and byte count; they do not carry the PNG bytes. Detection MUST verify those descriptors and send the verified images as multimodal user-message attachments. Before publication, the safe-output job MUST reject missing or mismatched staged data and rehydrate each verified image from the artifact. Image staging is requested only when a PR image attachment exists. Raw engine and MCP audit logs may independently contain tool inputs and are not covered by this transport separation.

The staged manifest MUST be at most 1 MiB when read for publication. Each PNG MUST NOT exceed 512 KiB, and the combined raw PNG attachment bytes across PR artifacts MUST NOT exceed 1 MiB, subject to any configured lower per-artifact limit. Collected agent output MUST fit the 1 MiB serialized safe-output envelope limit after image staging. Complete structured detector evidence, with PNG bytes replaced by SHA-256 digests and byte counts, MUST fit 64 KiB. These limits apply in addition to the configured per-artifact content limits.

Example MCP arguments after the agent writes the file:

```json
{
  "title": "Implement parser caching",
  "body": "The implementation plan is attached.",
  "artifacts": [
    {"type": "plan", "name": "Implementation plan", "path": "/tmp/gh-aw/agent/issue-plan.md"}
  ]
}
```

A trusted custom safe-output job MAY instead read a fixed declared file from its downloaded agent artifact and pass sanitized content to the body-only `createIssue` helper. Such custom-job source files MUST use the existing declared, redacted file transport and be addressed relative to the download root. See [attaching a text file from a custom job](/gh-aw/reference/custom-safe-outputs/#attaching-a-text-file-as-an-issue-artifact).

For binary files or downloadable originals, use a path-based file-upload operation instead. `upload_artifact` creates a run-scoped GitHub Actions artifact with configured retention and access controls; `upload_asset` publishes a persistent repository-branch asset. A published URL MAY be referenced in an issue body or a `link` issue artifact, but an upload operation and an issue artifact remain separate resources.

---

#### Type: create_issue_artifact

**Purpose**: Create one new [GitHub issue artifact](https://docs.github.com/en/rest/issues/artifacts?apiVersion=2026-03-10) on an existing issue. Experimental; opt in with `safe-outputs.create-issue-artifact`.

**Default Max**: 1

**Cross-Repository Support**: Yes

**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_issue_artifact",
  "description": "Experimental. Attach one new artifact to an existing GitHub issue without editing the issue or its existing artifacts. Provide artifact.name and exactly one of artifact.body or artifact.path. issue_number is required only for target: '*'.",
  "inputSchema": {
    "type": "object",
    "required": ["artifact"],
    "properties": {
      "artifact": {
        "type": "object",
        "required": ["name"],
        "oneOf": [{"required": ["body"]}, {"required": ["path"]}],
        "properties": {
          "name": {"type": "string", "minLength": 1, "pattern": ".*\\S.*"},
          "type": {"type": "string", "enum": ["generic", "plan", "link", "embedded_html"], "default": "generic"},
          "body": {"type": "string", "minLength": 1},
          "path": {"type": "string", "pattern": "^/"}
        },
        "additionalProperties": false
      },
      "issue_number": {"type": ["integer", "string"]},
      "repo": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries descriptions, the `secrecy` and `integrity` provenance fields used by all safe output tools, and a target requirement that makes `issue_number` mandatory when `target: "*"`.

**Operational Semantics**:

1. A call MUST supply one `artifact` object with `name`, optional `type` (`generic` by default, otherwise `plan`, `link`, or `embedded_html`), and exactly one of `body` or `path`. The MCP backend and privileged handler MUST enforce `max` (1–5 artifacts per run, default 1), `max-size` (default 1048576 UTF-8 bytes per body), and the non-empty `allowed-types` list (all supported types when omitted). A defaulted `generic` type is subject to the same allowlist. The MCP backend MUST apply the issue artifact file rules above and persist the complete body, never a file path or offload marker. The privileged handler MUST reject unresolved paths and enforce `max-size` both before and after sanitizing name and body.
2. `target` defaults to `triggering`. Only wildcard targets MAY use the caller's `issue_number`, including a supported temporary issue ID. An unresolved temporary selector MUST defer before configured authorization; a resolved temporary ID MUST belong to the selected repository. Fixed and triggering selectors ignore caller issue numbers. The repository MUST pass the configured repository policy. Live execution MUST verify the target is an issue rather than a pull request.
3. The detector MUST receive the complete structured output as evidence and be instructed to inspect the destination, name, format, and content as untrusted data. It MUST NOT fetch links or execute HTML to inspect them. Missing, invalid, or oversized evidence MUST NOT yield a clean verdict by omission. The handler manager MUST require a successful detection conclusion and apply WTD3 to warnings before authorizing or invoking this operation.
4. The privileged handler MUST use the authorized destination and configured credential with `issues: write` to call `POST /repos/{owner}/{repo}/issues/{issue_number}/artifacts` with API version `2026-03-10`. It MUST NOT edit the issue or upsert an existing artifact, and MUST NOT retry an indeterminate POST. An applied result MUST report the artifact number and its API-returned URL when provided. Staged mode MUST NOT call the write API.

**Configuration Parameters**:

- `max`: Artifacts per run (1–5, default 1)
- `max-size`: Maximum UTF-8 bytes per artifact body (default 1048576)
- `allowed-types`: Non-empty list of permitted artifact types (all supported types when omitted)
- `target`: Target issue selector (`triggering` by default, `*`, or a fixed issue number)
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `github-token` / `github-app`: Handler credential override
- `staged`: Staged mode override

**Security Requirements**:

- Artifact name and body undergo full sanitization; HTML artifacts use `allowed-only` URL filtering
- The MCP backend enforces the issue artifact file rules (workspace or `/tmp/gh-aw/agent` only, no symbolic or hard links, no `.git` components) before recording the request
- Body size is enforced in UTF-8 bytes before and after sanitization; oversized content is rejected, never truncated
- Repository and target authorization precede API access; the target MUST be an issue, not a pull request
- Threat detection MUST succeed (and WTD3 MUST be applied to warnings) before the operation is invoked; the compiler requires an AI-engine threat detection job when this output is enabled
- Indeterminate POST requests MUST NOT be retried

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue artifact creation

*GitHub App* (if using `safe-outputs.github-app` or `safe-outputs.create-issue-artifact.github-app` configuration):

- `issues: write` - Issue artifact creation
- `metadata: read` - Repository metadata (automatically granted)

#### Type: add_comment

**Purpose**: Add comments to existing issues, pull requests, or discussions.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: Yes (required for full conformance)

**MCP Tool Schema**:

```json
{
  "name": "add_comment",
  "description": "Add a comment to an existing issue, pull request, or discussion. Maximum input: 524288 characters, 10 mentions, and configured max-links URL occurrences (default: 50). Large agent content is automatically redacted to fit 65536 published characters, reserving complete footers and markers. Protected-frame overflow fails explicitly. Discussion comments require safe-outputs.add-comment.discussions: true.",
  "inputSchema": {
    "type": "object",
    "required": ["body"],
    "properties": {
      "body": {
        "type": "string",
        "maxLength": 524288,
        "description": "Final intended Markdown comment. Large agent content may be replaced with size-redaction notices; complete footers and markers are preserved. Mention and link limits apply before fitting."
      },
      "item_number": {
        "type": "number",
        "description": "Issue/PR/discussion number (auto-resolved from context if omitted)"
      },
      "comment_id": {
        "type": ["number", "string"],
        "description": "Existing issue or pull request comment ID to update. Valid only when safe-outputs.add-comment.target is \"*\" and the ID appears in safe-outputs.add-comment.allows-comment-ids."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Constraint Enforcement**: The MCP server enforces the bounded input length, mentions, and links before recording operations. Violations trigger immediate errors (see Section 8.3). The processor validates input again, automatically fits agent content after reserving attribution, and checks the complete final comment before publication.
2. **Context Resolution**: When `item_number` omitted, resolves from workflow trigger context.
3. **Related Items**: When multiple outputs created, adds related items section to comments.
4. **Footer Injection**: Appends footer according to configuration (typically 200-500 characters).
5. **Cross-Repository**: Supports `target-repo` configuration.

**Controlled Comment Reuse Extensions**:

These extensions apply to safe-output processor messages for `add_comment` (including system-generated status updates).

1. When message-level `target: "status"` is set and a reusable status comment ID is available from trusted workflow state, implementations MUST update the existing issue/PR comment instead of creating a new comment.
2. When message-level `target: "status"` is set but no reusable status comment ID is available from trusted workflow state, implementations MUST create a new comment.
3. Message-level `target: "status"` MUST be rejected for discussion comments; status-comment reuse is valid only for issue and pull request comments.
4. The MCP input schema for `add_comment` MAY expose `comment_id` as an agent-controlled input only for workflows that configure `safe-outputs.add-comment.target: "*"`.
5. When an agent supplies `comment_id`, implementations MUST reject the operation unless `safe-outputs.add-comment.allows-comment-ids` is configured and contains that exact positive integer ID. The allowlist is trusted workflow state and MAY be computed by earlier workflow steps.
6. Agent-supplied `comment_id` MUST NOT be honored for discussion comments and MUST NOT be treated as a substitute for the trusted status comment ID used by `target: "status"`.
7. When updating an existing comment through either controlled reuse path, implementations SHOULD skip hide-older-comments behavior for that operation.
8. With `replace-older-comments: true`, implementations MUST update the newest issue/PR comment on the target item authored by the authenticated workflow identity whose `gh-aw-workflow-call-id` marker matches the current caller workflow, or create a new comment if none matches. Author eligibility and unavailable-identity bot fallback MUST follow [GP5d](#gp5d-authenticated-author-and-bot-validation). When no caller ID is available, implementations MAY use the workflow ID marker instead. The replacement MUST include the newly generated body, footer, and markers; staged mode MUST NOT perform the lookup or update. Explicit trusted comment reuse takes precedence.

**Enforced Constraints**:

| Constraint | Limit | Error Code | Example Error Message |
|------------|-------|------------|----------------------|
| Input body length | 524288 characters | E006 | "Comment body exceeds maximum length of 524288 characters (got 524289)" |
| Body length (complete comment including footer) | 65536 characters | E006 | "Comment body exceeds maximum length of 65536 characters (got 70000)" |
| Mentions | 10 per comment | E007 | "Comment contains 15 mentions, maximum is 10" |
| Links | `safe-outputs.add-comment.max-links` (default: 50) in agent content | E008 | "Comment contains 60 links, maximum is 50" |

The final limit includes all attribution and metadata. The processor reserves
their actual size automatically; callers do not need to estimate footer headroom.
If protected content alone cannot fit, publication fails rather than shortening it.

The link limit counts URL occurrences, not distinct URLs, and excludes trusted generated footer and metadata links. `max-links` accepts a positive integer and is enforced at both tool invocation and posting time. Generated metadata remains subject to final-body length and mention limits.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: Filter by type ("issue", "pull_request", "discussion", "*"). This configuration field applies to static workflow configuration (`safe-outputs.add-comment.target`) and is distinct from the runtime per-message `target: "status"` extension above.
- `allows-comment-ids`: Trusted allowlist of issue/PR comment IDs that the agent may update with `comment_id` when `target: "*"` is configured. This field is REQUIRED before any agent-supplied `comment_id` is honored. Accepts an array of positive integer IDs, strings containing positive integer IDs, or a GitHub Actions expression that resolves to such a list.
- `hide-older-comments`: Hide previous workflow comments
- `replace-older-comments`: Replace the newest matching issue/PR comment instead of creating another (default: false). MUST NOT be enabled together with `hide-older-comments`.
- `discussions`: Control `discussions:write` permission (default: false). Set to `true` to comment on discussions.
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist

**Security Requirements**:

- Body undergoes full sanitization; `@mentions` are neutralized except for the parent item's author and configured mention aliases
- Length, mention, and link limits (see Enforced Constraints) validated before and after footer injection
- Cross-repo validation against `allowed-repos`
- Agent-supplied `comment_id` rejected unless `target` is `"*"` and the ID is listed in `allows-comment-ids`; never honored for discussion comments

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Comment creation on issues
- `pull-requests: write` - Comment creation on pull requests
- `discussions: write` - Comment creation on discussions (only when `discussions: true`)

*GitHub App* (if using `safe-outputs.github-app` or `safe-outputs.add-comment.github-app` configuration):

- `issues: write` - Comment creation on issues
- `pull-requests: write` - Comment creation on pull requests
- `discussions: write` - Comment creation on discussions (only when `discussions: true`)
- `metadata: read` - Repository metadata (automatically granted)

**Permission Control via `discussions` Field**:

The optional `discussions` boolean field controls whether `discussions:write` permission is requested:

- **Default behavior** (`discussions: false` or omitted): Excludes `discussions:write` permission. This is safe for environments where the GitHub App lacks Discussions permission and avoids 422 errors during token generation.
- **Opt-in** (`discussions: true`): Includes `discussions:write` permission. Use this when the workflow needs to comment on discussions and the GitHub App has Discussions permission granted.

**Example Configuration**:

```yaml
safe-outputs:
  github-app:
    app-id: ${{ secrets.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
    owner: 'myorg'
    repositories: ['myrepo']
  add-comment:
    target: "*"
    max: 1
    discussions: true   # Opt in to discussions:write permission
```

**Notes**:

- By default, requires write permissions only for `issues` and `pull-requests`; `discussions:write` is opt-in
- Set `discussions: true` to add `discussions:write` and enable commenting on discussions
- Discussion-related safe outputs (`create-discussion`, `close-discussion`, `update-discussion`) independently add `discussions:write` permission when configured
- Cross-repository commenting requires appropriate permissions in target repository
- When `safe-outputs.add-comment.target` is `"*"`, requests MUST include at least one of `item_number`, `pr_number`, or `pr`; `item_number` is the canonical field.

**Target Authorization**:

**AC-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**AC-002**: For `target: "triggering"`, the processor MUST use only the issue, pull request, or discussion number from trusted triggering-event context and MUST ignore any agent-supplied `item_number`, `pr_number`, or `pr`.

**AC-003**: For a fixed numeric `target`, the processor MUST use the configured item number and MUST ignore any conflicting agent-supplied identifier.

**AC-004**: Only `target: "*"` MAY select an item from the agent-supplied identifier.

**AC-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

---

#### Type: create_pull_request_artifact

**Purpose (experimental)**: Publish one [native pull request artifact](https://docs.github.com/en/rest/pulls/artifacts) per call. Opt in with `safe-outputs.create-pull-request-artifact`. The default `max` is 1 (range 1–5). Cross-repository publication is not supported.

**MCP Tool Schema**:

The MCP tool requires a stable `name` and exactly one of inline `content` or a `file` basename. `artifact_type` defaults to `generic` (Markdown); `embedded_html` is also supported. `allowed-types` MUST be a nonempty subset of these types and defaults to both. Names MUST contain at most 231 Unicode characters, start with a letter or number, and end with a letter, number or combining mark. Only letters, numbers, combining marks, spaces, periods, underscores and hyphens are permitted. ASCII digit-only identifiers are forbidden.

**Configuration Parameters**:

The agent-side backend MUST snapshot regular files directly under `/tmp/gh-aw/agent/` without following links. When set, `allowed-extensions` is a nonempty list of lowercase, dot-prefixed extensions matched against the final filename suffix case-insensitively for reports and attachments. It does not affect inline content. The publisher MUST NOT read agent-supplied paths.

`max-size` limits nonblank UTF-8 report bytes before and after sanitization and after URL substitution, defaulting to and capped at 32 KiB. Only `generic` accepts `attachments`: distinct PNG basenames, each referenced as `![alt](basename.png)`. There is no gh-aw attachment-count limit; GitHub may impose its own acceptance limits. `max-attachments-size` limits combined PNG bytes per report, defaulting to and capped at 1 MiB. Each PNG is limited to 512 KiB, and all PR artifact images in the output share a 1 MiB raw-byte budget. Both size settings accept positive whole-byte counts or size strings like `16kb`. The publisher validates the PNG chunks, strips ancillary metadata, reserves each upload for the verified base repository and PR, then substitutes the returned GitHub asset URL. `embedded_html` accepts only [declarative report markup](/gh-aw/reference/safe-outputs-pull-requests/#content-limits-and-troubleshooting). The serialized agent output after image staging MUST fit 1 MiB, and the detector's structured evidence, with PNG data replaced by digests and byte counts, MUST fit 64 KiB. Image-bearing detection requires a multimodal-capable model and the Copilot CLI or Codex detector; unsupported detectors MUST fail. Missing, degraded or unsuccessful AI threat detection MUST prevent publication.

**Operational Semantics**:

`target` is `triggering` by default, a fixed PR number, or `"*"` requiring a positive `pull_request_number`. Use the matching event PR's head SHA or require the evaluated `head_sha` when absent. The trusted job MUST verify the live head before writing, including after attachment uploads, and MUST NOT retarget stale evidence. Staged and read-only previews validate without mutation.

The publisher MUST use `PUT /repos/{owner}/{repo}/pulls/{pull_number}/artifacts/{identifier}` by caller-scoped name with `type`, `body` and `commit_oid`. A 201 creates an artifact and a 200 versions it; the type is immutable. Do not replace by number, delete, or replay indeterminate writes. Record only validated metadata in `safe_output.result`: artifact number and name, type, repository, PR, commit, body byte count and SHA-256, outcome and error class when available. Never include body or upload data in telemetry.

**Security Requirements**:

The publisher MUST NOT read agent-supplied paths, MUST sanitize report content, MUST verify the live head SHA before every write, and MUST NOT publish when AI threat detection is missing, degraded or unsuccessful. Telemetry MUST NOT contain report or upload data.

**Required Permissions**:

Only the publisher job needs `pull-requests: write`. The agent job MUST remain read-only.

#### Type: create_pull_request

**Purpose**: Create pull requests to propose code changes.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: Yes (required for full conformance)

**MCP Tool Schema**:

```json
{
  "name": "create_pull_request",
  "description": "Create a new pull request to propose code changes.",
  "inputSchema": {
    "type": "object",
    "required": ["title", "body"],
    "properties": {
      "title": {"type": "string"},
      "body": {"type": "string"},
      "branch": {"type": "string", "description": "Source branch (defaults to current)"},
      "base": {"type": "string", "description": "Target base branch override (allowed only when configured by allowed-base-branches)"},
      "labels": {"type": "array", "items": {"type": "string"}},
      "draft": {"type": "boolean", "description": "Create as draft (default: true)"},
      "temporary_id": {"type": "string"},
      "artifacts": {"type": "array", "maxItems": 5, "description": "Pull request artifacts to publish on the created pull request (limited by max-artifacts)"}
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Branch Validation**: Source branch must exist and contain changes.
2. **Base Branch**: Defaults to repository default branch.
3. **Draft Status**: Creates as draft by default for safety.
4. **Auto-Commit**: When `commit-changes: true`, commits workspace changes before PR creation.
5. **Reviewer Assignment**: Auto-requests reviewers if configured.
6. **Branch Name Normalization**: The agent-supplied branch name is sanitized (invalid characters replaced; casing preserved). When `preserve-branch-name: false` (default), a random hex salt suffix is appended to ensure uniqueness across runs. When `preserve-branch-name: true`, the salt suffix is omitted so the branch name appears verbatim (useful for repository naming conventions, e.g. `bugfix/BR-329-red`).
7. **Remote Branch Collision Handling**: When the resolved branch name already exists on the remote, behavior depends on the configuration:

   | `preserve-branch-name` | `recreate-ref` | Behavior on collision |
   |---|---|---|
   | `false` (default) | n/a | Append random hex suffix to local branch name and continue |
   | `true` | `false` (default) | Surface `push_failed`; caller falls back (e.g. opens an issue when `fallback-as-issue: true`) |
   | `true` | `true` | Replace the remote ref without deleting it, only if it still points to the observed commit. Signed commits are replayed on a temporary branch before an atomic ref update; unsigned pushes use an explicit Git lease. Validation or push refusal leaves the existing ref unchanged. |
   Before replacement, the handler checks for open pull requests using the head repository and branch. It refuses replacement if another base uses the branch, the matching pull request does not satisfy the configured draft policy, or review safeguards cannot be verified. When independent review is required, existing auto-merge or retained approvals prevent replacement. Protected-file issue fallback uses the artifact instead of replacing an existing branch. After a successful replacement, reuse updates the pull request title and body. Policy checks and ref publication are not atomic; concurrent pull request changes can occur between them.
8. **Distinct Upstream and Head Repositories**: `target-repo` identifies the upstream repository that receives the pull request and owns the base branch. `head-repo`, when configured, identifies the repository that receives the pushed branch. When `head-repo` is omitted, the head repository defaults to `target-repo`.
9. **Owner-Qualified Head Reference**: When `head-repo` differs from `target-repo`, the created pull request MUST use an owner-qualified head reference identifying the head repository owner and pushed branch. Unqualified same-name branch references MUST NOT be used in fork-backed mode.
10. **Ephemeral Fork Branch Model**: When `head-repo` differs from `target-repo`, implementations SHOULD create or refresh an ephemeral branch in `head-repo` from the resolved upstream base SHA, apply the agent changes, and open the pull request back to the upstream base. Implementations MAY support explicit synchronization of that ephemeral branch with a newer upstream base, but implicit reuse of arbitrary pre-existing fork branches MUST NOT occur.
11. **Summary and Manifest Provenance**: Successful executions MUST record `head_repo` in the safe-output summary and machine-readable manifest.
12. **`head_repo` Required for Same-Organization Forks**: The owner-qualified head reference (requirement 9) alone is insufficient when `head-repo` and `target-repo` share the same owner/organization, because multiple repositories under that owner can define the same branch name. Whenever `head-repo` differs from `target-repo` — including when both share the same owner/organization — every pull request creation or update API call MUST include the `head_repo` parameter naming the head repository, in addition to the owner-qualified `head` reference.
13. **Maintainer Editability for Credentialed Forks**: When `head-repo` differs from `target-repo` and an effective head-repository credential is configured, including a credential minted from `head-github-app` after precedence resolution, pull request creation MUST set `maintainer_can_modify` to `false`. This restriction MUST apply only to new pull request creation. Same-repository creation, cross-repository creation without a dedicated effective head credential, and updates to an existing pull request MUST NOT add or change this field. Existing pull request updates MUST remain limited to the specified title and body updates.
14. **Signed Commit Delivery**: Branch delivery MUST satisfy the [signed commit delivery requirements](#signed-commit-delivery-requirements), shared with `push_to_pull_request_branch`.
15. **Transport Integrity**: Patch/bundle application and publication MUST satisfy the shared [transport integrity requirements](#patch-and-bundle-transport-integrity-requirements).
16. **Bundle Git Operations**: Bundle inspection and prerequisite recovery MUST satisfy [BGO-001–003 and BGO-008](#bundle-git-operations-and-validation-baselines). Optional unsigned push baselines (BGO-004–007) apply only to `push_to_pull_request_branch`.
17. **Review-First Merge Gate**: Auto-merge MUST satisfy [WTD4](#105-warn-mode-threat-detection-failure-policy) for both detection caution and protected-files `request-review` requirements, regardless of whether `REQUEST_CHANGES` succeeds. A failed required `REQUEST_CHANGES` review, including rejection because the authenticated bot authored the pull request, MUST leave auto-merge disabled and emit guidance requiring an independent reviewer. Implementations MUST NOT downgrade the only blocking review to `COMMENT` and continue into auto-merge.
18. **Agent Label Filtering**: Apply the same `allowed-labels` rules as `create_issue`, including for agent labels carried over to fallback issues. Framework labels, including threat-detection labels, MUST remain unaffected. Staged previews MUST report the filtered label set.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target-repo`: Upstream repository that receives the pull request and supplies the base branch
- `head-repo`: Optional repository that receives the pushed head branch. MUST either equal `target-repo` or identify a configured automation-owned fork
- `allowed-repos`: Cross-repository allowlist applied to both `target-repo` and `head-repo`
- `base-branch`: Target base branch for the PR. When omitted, the handler resolves the base branch in this order: (1) the runtime checkout manifest entry for the target repository, (2) the local checkout's `origin/HEAD`, (3) the repository default branch via `GET /repos/{owner}/{repo}`. Explicit configuration is RECOMMENDED when the safe-outputs job runs without repository credentials (e.g. cross-repo private targets).
- `allowed-branches`: Allowed source branch patterns for `branch` tool input. Matching MUST be case-sensitive. The `*` operator MUST NOT match `/` (for example, `*` matches `fix-foo` but not `fix/foo`), while `**` MAY match across `/` separators.
- `allowed-base-branches`: Allowed base-branch override patterns for per-run `base` tool input
- `draft`: Draft status
- `auto-merge`: `false` (default), `true` (squash), or `squash`, `merge`, `rebase`. Detection caution, protected-files `request-review`, or a failed required `REQUEST_CHANGES` review overrides enablement; see WTD4.
- `commit-changes`: Auto-commit workspace
- `reviewers`: Auto-request reviewers
- `labels`: Auto-apply labels
- `allowed-labels`: Optional exact-name and simple-glob allowlist applied only to agent-supplied labels
- `title-prefix`: Prepend to titles
- `footer`: Footer override
- `github-token`: Optional credential for upstream pull request creation and related upstream metadata operations
- `review`: Optional separate caution review credentials. Exactly one of nested `github-token` or `github-app` MUST be configured. Only the automated protected-file or detection-caution `REQUEST_CHANGES` publication MUST use this identity; all other operations MUST retain their existing clients. Credentials MUST remain in the trusted safe-output job and MUST NOT appear in agent configuration. The App token MUST request only `pull-requests: write`, scope access to target repository names, and be revoked after the job. Review-only App preparation and minting failures MUST NOT prevent PR creation or unrelated safe outputs. When omitted, the existing PR client MUST remain the default. Configured unavailable credentials or a failed review MUST produce a warning without author-client or `COMMENT` fallback. Caution PR auto-merge MUST remain withheld regardless of review success.
- `head-github-token`: Optional credential for `head-repo` branch writes. When specified, it SHOULD be limited to `contents: write` on `head-repo`
- `head-github-app`: Optional GitHub App configuration to mint an ephemeral credential for `head-repo` branch writes at runtime. When `head-github-app` is configured, the minted token takes precedence over `head-github-token`. The app installation MUST have `contents: write` on `head-repo`
- `allow-full-history-fetch`: Literal boolean, default `false`, independently scoped to this handler. Permits potentially unbounded bundle prerequisite recovery; does not enable downloads for optional validation baselines.
- `preserve-branch-name`: When `true`, use the agent-supplied branch name verbatim without appending a random salt suffix (default: `false`)
- `recreate-ref`: When `true` (and `preserve-branch-name: true`), allows the handler to replace a colliding remote branch in place, except the repository's default branch. When `false` (default), an existing remote branch under `preserve-branch-name: true` causes a fallback rather than overwriting the remote ref. Has no effect when `preserve-branch-name: false`. (default: `false`)
- `max-artifacts`: Integer 0–5, default `0`. Positive values opt in to the optional `artifacts` tool input, each published as a [pull request artifact](#type-create_pull_request_artifact) on the created pull request. `0` disables the field; the MCP backend and handler MUST reject non-empty `artifacts` without creating the pull request.

**Pull Request Artifacts**: Each `artifacts` entry accepts `name`, `artifact_type` (`generic` or `embedded_html`), exactly one of `content` or `file`, and, for Markdown, `attachments` (PNG basenames referenced as `![description](filename.png)`). The MCP backend MUST snapshot `file` and PNG attachments with the configured `create-pull-request-artifact` policy or that output's default limits, and the queued output, including artifacts, MUST fit within 1 MiB. Compilation MUST reject opt-in inline artifacts without AI threat detection and require complete, readable structured evidence, including in warn mode.

The safe-output manager MUST order the PR after queued producers referenced by `#aw_ID` in artifact content, excluding the PR's own `temporary_id`. After creation, the handler MUST resolve these references, including the PR's own ID, and MUST NOT publish an artifact with unresolved references. Publication MUST use `create_pull_request_artifact` semantics and require a `success` threat detection conclusion, the workflow repository as target, GitHub.com, and a confirmed PR head. For an extra CI-trigger commit, the handler MUST guard the push with the previously pushed SHA as the expected remote head; if the head cannot be confirmed, it MUST skip publication.

Artifact failures MUST be isolated per artifact and reported in the result, execution record, manifest, and step summary as sanitized statuses and URLs; they MUST NOT fail the created pull request or prevent remaining artifacts from being attempted. Staged runs MUST NOT publish artifacts.

##### Unsigned Pushes from Runtime Checkouts

For `create_pull_request` and `push_to_pull_request_branch` with
`signed-commits: false`, a push from a manifest-identified runtime checkout
to the authorized same-repository PR destination MUST use the PR API
credential, including any per-handler override, unless an explicit checkout
`github-token` is in use or a destination-scoped checkout write credential was
successfully minted. In those cases, the handler MUST retain the checkout
credential. An ordinary checkout App mint MUST NOT be treated as a write grant,
and a skipped optional mint MUST NOT be treated as a successful mint.
Otherwise, the handler MUST verify the
selected checkout path and its effective fetch and push origin URLs before
using the credential. A missing PR API credential MUST fail closed. The credential
MUST be used only for the push, without following HTTP redirects. Persisted Git
configuration MUST remain unchanged even on push failure. Other checkouts, signed delivery, fork delivery,
and the shared Git credential MUST remain unchanged.
When using the PR credential, LFS-enabled runtime checkouts MUST be rejected
rather than bypassing LFS uploads or enabling arbitrary Git hooks.

##### Signed Commit Delivery Requirements

These requirements apply to `create_pull_request` and `push_to_pull_request_branch` signed delivery, including new-branch GraphQL publication and rebasing stale commits before GraphQL signed delivery.

**SCD-001**: After a successful rebase onto the current GraphQL parent, `HEAD` MUST remain attached to the checked-out delivery branch, and that named branch MUST point to the rebased tip. A rebase MUST NOT leave the named branch at its pre-rebase tip while advancing a detached `HEAD`.

**SCD-002**: If GraphQL signing subsequently fails and direct git-push fallback is permitted, the fallback MUST push the rebased named branch, not its pre-rebase tip. A remote branch seeded at the current GraphQL parent MUST receive the rebased changes without requiring a force push or ref deletion to compensate for a stale local branch.

**SCD-003**: Rebase attachment MUST NOT broaden fallback policy or change signing defaults, credential selection, or head-repository routing. When the shared delivery helper is invoked with `allowGitPushFallback: false`, a signed-delivery failure MUST fail without attempting an unsigned push. Unsupported commit shapes and policy violations MUST continue to refuse unsigned fallback.

**SCD-004 — Confirmed recovery of an unacknowledged new-branch publication**: For a new signed GraphQL `create_pull_request` branch publication where the target branch is required to be absent and execution is not a staged replay, the implementation MUST include a unique per-publication `GH-AW-Publication-ID <UUID>` marker in the commit message before the submitted body. The marker MUST remain outside the final Git trailer block so existing `Signed-off-by` and `Co-authored-by` trailers retain their meaning. Only an HTTP timeout or server error, or a network/fetch failure after dispatching the GraphQL mutation, is an ambiguous write eligible for reconciliation. Claim pre-dispatch failures, definite HTTP rejections, and workflows-scope timeout rejections MUST NOT be classified as indeterminate. Reconciliation MUST NOT replay the mutation and MUST verify all of the following:

1. The branch head is a valid commit different from the expected parent.
2. The commit has exactly one parent, equal to the expected head OID.
3. GitHub reports the commit signature as verified.
4. The complete commit message, including the publication-ID marker and original trailer block, exactly matches the submitted message.
5. The resulting tree differs from the expected parent by exactly the submitted additions and deletions, using the transformed addition contents actually submitted to GraphQL.
6. If the branch still points to the expected parent, the implementation MAY perform a short, bounded series of read-only head checks for delayed visibility. It MUST stop polling immediately when the head changes.
7. A final branch read returns the same verified head OID.

If any verification step is absent, fails, is mismatched, or the branch remains unchanged or is advanced by a competing commit, the publication MUST be indeterminate. The handler result, execution evidence, retry decision, and user-facing message MUST preserve `operation_outcome: "indeterminate"` only for this uncertain remote-write outcome. The message MUST identify the branch and a sanitized error category and instruct the user to inspect the branch before retrying. An indeterminate publication MUST fail the `create_pull_request` operation and MUST NOT create the pull request, create a fallback issue, replay the commit, or publish a CI-trigger empty commit. A pre-write validation failure MUST remain a definite failure and MUST NOT carry the indeterminate marker.

On verified recovery in a queue Claim, the original GraphQL effect receipt MUST be reconciled exactly once to `outcome: "succeeded"` with the recovered commit OID; it MUST NOT remain `unknown` or be duplicated. When a CI-trigger token is configured, the handler MUST retain the normal CI-trigger operation using the verified recovered head as its expected remote head. If that head changes or cannot be synchronized, the CI-trigger write MUST stop without replacing the competing tip. Existing replacement, staged-replay, and REST delivery behavior MUST remain unchanged.

**Conformance Evidence**: `actions/setup/js/push_signed_commits.test.cjs` verifies marker placement before sign-off/co-author trailers on successful and recovered commits, reconciles delayed head visibility after HTTP 408 and structured connection-reset errors without replaying the mutation, stops after a competing head appears, and records the recovered Claim effect once with its commit OID. `actions/setup/js/create_pull_request.test.cjs` distinguishes recovered PR creation from indeterminate publication and confirms CI triggering uses the recovered head. `actions/setup/js/extra_empty_commit.test.cjs` verifies the CI helper stops when that expected head changes and does not fall back to a branch-overwriting push.

##### Patch and Bundle Transport Integrity Requirements

These requirements apply to `create_pull_request` and `push_to_pull_request_branch`, including unsigned delivery, bundle recovery, signed delivery, PR/issue publication retries, and optional CI-trigger commits. They bind handler-time policy validation and Git consumption to captured bytes; capture alone does not establish policy approval or detection provenance.

**PTI-001 — Trusted capture**: Producer and consumer MUST derive canonical transport paths from the same validated branch and fully qualified, authorized target repository slug, not raw agent-supplied repository/path values or the head repository of a fork-backed delivery. Bare names and surrounding whitespace MUST be normalized by repository authorization before path resolution. Producers MUST qualify filenames even for the implicit workflow repository. Consumers MAY accept a unique legacy unqualified namespace, but MUST reject multiple matching namespaces before capture or side effects, including duplicate patches/bundles and a patch in one namespace paired with a bundle in another. They MUST NOT search another default repository after resolving an explicit target. For each resolved patch or bundle, the handler MUST capture raw bytes, a cryptographic digest, and descriptor-verified device/inode identity. Opens MUST reject symlinks and nonregular files without blocking on FIFOs. Missing or unreadable resolved artifacts MUST fail closed, including in allow-empty mode.

**PTI-002 — Stable consumption**: Git operations that consume a captured path MUST receive a private, read-only snapshot outside the checkout, not the agent-writable original. A bundle's verification, head discovery, imports, and recovery retries MUST use the same snapshot unless a trusted transformation explicitly replaces it. Capture and snapshots MUST preserve raw bytes, including non-UTF-8 data. A compact incremental bundle preview MUST NOT be consumed as a substitute for the captured bundle or as input to `git am`.

**PTI-003 — Integrity boundaries and cost**: Full content-digest and identity checks of originals and existing snapshots MUST run at transport reads/application, immediately before publication attempts, and at handler completion. Publication includes remote ref creation/deletion, signed mutations, direct pushes, PR creation, and issue fallbacks; each retried attempt MUST recheck. Successful PR and fallback-issue creation MUST also recheck after the awaited API request and before returning its response to callers that can enable auto-merge, close older PRs, or assign a coding agent. Unrelated local commands MAY use lightweight identity/type/size checks, but these MUST NOT replace byte checks at trust boundaries. Implementations MUST cache snapshot digests and MUST NOT reread or hash full artifacts around every unrelated command.

**PTI-004 — Trusted transformations**: Temporary-ID substitution and commit-title suffixing MUST operate on captured bytes and affect only trusted in-memory content and its private snapshot. They MUST NOT rewrite canonical artifacts or refresh the original digest/identity baseline from disk. The transformed bytes consumed by Git MUST be the trusted transformation of the validated input.

**PTI-005 — Permanent failure**: An integrity failure MUST remain sticky for the invocation and prevent further application or publication. It MUST NOT enter conflict recovery, publication fallbacks, or transient/rate-limit retries, regardless of branch names, paths, or message substrings. The shared retry loop MUST reject the stable integrity error classification before invoking any custom retry classifier. A previously completed remote write is not rolled back by this contract; implementations MUST NOT claim transactional rollback across GitHub operations.

**PTI-006 — Restricted cleanup**: Integrity failure MUST NOT prevent registered local cleanup of temporary bundle refs, an in-progress patch application, or a bundle-rewrite rebase. Rewrite rollback MUST be registered before mutation and pinned to the original checkout and trusted pre-rewrite HEAD; only the registered rebase abort and restoration to that exact HEAD MAY bypass the sticky failure. Explicit and finalizer patch aborts MUST be no-ops when no apply session exists in the pinned checkout, without suppressing genuine abort failures. Cleanup MUST be limited to resources registered by the current guard and pinned to the original checkout; it MUST NOT permit arbitrary resets, ref deletion, remote writes, or renewed artifact consumption. Private snapshots MUST be disposed on success and failure, even when Git cleanup fails. Cleanup failures MUST be surfaced rather than treated as success.

**PTI-007 — Diagnostics**: Capture and verification MUST preserve filesystem error causes and distinguish operation, nonregular input, identity replacement, and content mismatch. Handler errors MUST expose the stable `ERR_TRANSPORT_INTEGRITY` classification, including when an intermediate helper wraps the error. Logs MUST use safe operation/reason/system-code diagnostics and MUST NOT expose artifact contents, secret values, or raw filesystem cause text.

**Conformance Evidence**:

| Requirement | Implementation | Regression evidence |
|---|---|---|
| PTI-001–004 | `safe_outputs_handlers.cjs`, `resolve_transport_paths.cjs`, `transport_integrity.cjs`, both PR handlers | `safe_outputs_handlers.test.cjs` producer/consumer round trips; `resolve_transport_paths.test.cjs`, `transport_integrity.test.cjs`, `transport_integrity_handlers.test.cjs` |
| PTI-003 cost bound | Lightweight local checks and cached snapshot digests | An 8 MiB bundle and 100 unrelated commands require zero full-file reads and hashes; subsequent publication still rejects same-size mutation |
| PTI-005 | `error_recovery.cjs`, `create_or_update_pull_request.cjs`, guarded publication callbacks | `error_recovery.test.cjs`, `create_or_update_pull_request.test.cjs`; real typed errors with network/timeout/rate-limit paths |
| PTI-006–007 | Registered cleanup and structured diagnostics in `transport_integrity.cjs` | `transport_integrity_git.test.cjs` verifies real Git refs, conflicting-rebase rollback, and malformed-patch aborts; helper tests cover checkout pinning, failed cleanup, cause retention, and safe logging |

All implementation and test paths in this table are under `actions/setup/js/`. The bounded [transport lifecycle model](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputTransport.tla) specifies stable consumption, failure, retry, cleanup, and diagnostic invariants; it does not prove filesystem isolation or cryptographic collision resistance.

##### Offline Generation and Deferred Object-Pack Recovery

These requirements apply to agent-side generation for `create_pull_request` and
`push_to_pull_request_branch` and the separate trusted publisher. They refine
AGG-001–005 in the [compiler threat specification](https://github.com/github/gh-aw/blob/main/specs/compiler-threat-detection-spec.md).
Bounded object-pack recovery is distinct from ordinary bundle-prerequisite
recovery under BGO-002; `allow-full-history-fetch` MUST NOT grant network authority
to generation or remove object-pack budgets.

**OGR-001 — Local-only generation**: Generation and helper-mediated Git inspection
MUST deny all transports and lazy downloads with `GIT_ALLOW_PROTOCOL=""` and
`GIT_NO_LAZY_FETCH=1`, and MUST disable repository-configured executable hooks,
filters, and helpers. Caller environment, repository configuration, and recovery
flags MUST NOT weaken this guard. Generation MUST NOT receive publisher
credentials. Missing data MUST NOT trigger fetch, unshallowing, sparse expansion,
or configuration mutation in the agent checkout. Successful local generation MUST
remain the fast path.

**OGR-002 — Raw staged input**: Staged changes MUST be derived from an isolated
index and descriptor-pinned raw workspace files rather than repository-managed
filters or `git add` semantics. Traversal MUST reject symlinked/replaced parents
without consuming bytes outside the pinned workspace. File symlinks MAY be staged
as link text but MUST NOT be dereferenced; other nonregular inputs MUST be rejected.
Staged generation MUST NOT queue deferred object-pack recovery.

**OGR-003 — Selected offline packaging**: Eligible non-staged failures MAY return
`result: "queued"` with `recovery: "object-pack"`; this MUST NOT report publication
success. Packaging MUST export only locally available objects selected from the
pinned commit, using a non-thin, delta-free pack. Local baseline refs MAY exclude
already-reachable objects as size hints only; they MUST NOT authorize publisher
baselines or remote requests. Unrelated branches, tags, and unreachable history
SHOULD NOT be exported. Missing agent-created bytes MUST fail explicitly.

**OGR-004 — Complete preview and pre-upload guard**: The ordinary `.patch`
artifact MUST preview every packed object's bytes, including intermediate history;
the `.bundle` artifact MAY contain the versioned envelope. Before artifact upload,
a post-redaction guard MUST independently parse the bounded pack, reconstruct its
complete preview, and remove any envelope whose paired preview is missing,
redacted, forged, or mismatched. Removal or scanning failures MUST prevent upload.
Scan roots MUST stay within the established artifact roots, not inherit
agent-written environment values or authorize external memory mounts.
The guard MUST reject traversal through symlinks outside the canonical approved
roots. Generated validation steps MUST pin additional roots, including an empty
list when none are configured.
Experimental drive mounts outside those roots MUST fail validation before upload;
an unchanged but unredacted preview MUST NOT authorize its binary envelope.
Before network access or import, the publisher MUST repeat bounded pack and
complete-preview validation. Agent-supplied checksums alone MUST NOT establish
preview completeness or authorization.

**OGR-005 — Isolated trusted recovery**: The publisher MUST initialize a clean bare
repository without copied configuration, hooks, remotes, alternates, or worktree.
All network operations MUST use its independently authorized HTTPS repository and
credential and finish before untrusted object import. Ancestry search MUST use a
finite increasing treeless-fetch schedule, pin the first resolved baseline, and
deepen only after successful but insufficient history. Required tree snapshots
MUST derive from independently fetched trusted commits. Missing blobs MAY be
requested only when their identities were independently read from trusted trees;
uploaded graph edges MUST NOT authorize requests. Authentication, filtering, and
other fetch failures MUST fail without retry or unfiltered fallback. Native import
validation and strict fsck MUST remain enforced; promisor treatment MUST NOT
excuse missing agent-created bytes. Subsequent regeneration MUST remain offline.

**OGR-006 — Repository-controlled resource budgets**: All object-pack-specific
object counts, uncompressed/pack/preview/header byte bounds, tree/scan entry
budgets, hydration bytes, command/network deadlines, subprocess-output buffers,
fetch batch size, and history-depth schedule MUST be configurable through the
four documented [repository variables](/gh-aw/reference/checkout/#repository-configured-recovery-limits):
`GH_AW_OBJECT_PACK_MAX_BYTES`, `GH_AW_OBJECT_PACK_MAX_OBJECTS`,
`GH_AW_OBJECT_PACK_TIMEOUT_MS`, and `GH_AW_OBJECT_PACK_FETCH_DEPTHS`.
Subordinate byte/entry/batch/deadline limits MUST use the documented shared ratios
rather than separate configuration values, preserving existing defaults.
Unset/empty bindings MUST retain finite defaults. Numeric settings MUST be
positive decimal integers within runtime representation limits; depths MUST be
finite and strictly increasing. Invalid settings MUST fail explicitly without
logging their values or silently falling back. Compiler-generated bindings MUST
reach generation, gateway and nested MCP containers, upload validation, and
publishing. Upload-validation steps and publishers MUST independently source
trusted repository values, not uploaded metadata or agent-written environment
files. Pack/header/preview bounds MUST be consistent across these stages. Hydration
is checked after each transfer batch; depth and time budgets MUST NOT be described
as network-byte bounds. Raising budgets MUST NOT weaken authorization or validation.

**OGR-007 — Baseline and publication preservation**: Full recovery MUST use the
authorized base and preserve applicable trusted dispatch-SHA baselines.
Incremental recovery MUST use the triggering PR's exact pre-agent head SHA and
independently authorize its live head repository, never substituting upload
metadata or a newer remote head. Reconstructed outputs MUST undergo ordinary
Claim scoping, exclusions, compilation notices, explicit transport selection,
file/history protection, size limits, signing, and publication-integrity checks.
Only private transport snapshots MAY change; original uploads MUST remain immutable.

**OGR-008 — Actionable failures and manual recovery**: Recovery failures MUST
preserve original checkout-provisioning and structured operation-limit guidance
without exposing raw subprocess diagnostics, content, credentials, or filesystem
paths. Fallback instructions MUST treat object-pack envelopes as envelopes, not
ordinary Git bundles or `git am` input. They MUST identify immutable artifacts,
verify their identities, reconstruct from publisher-resolved baseline/tip values
in a clean complete clone, and preserve exclusions.

**Conformance Evidence**:

| Requirements | Implementation / regression evidence |
|---|---|
| OGR-001–003 | `git_helpers.cjs`, generation helpers, `object_pack_transport.cjs`; `object_pack_transport.test.cjs`, `safe_outputs_handlers_recovery.test.cjs`, and real-Git generation regressions |
| OGR-004 | `inspectObjectPack` and `validate_recovery_envelopes.cjs`; forged/secret/omitted-preview, configured-boundary, failed-removal, and compiler upload-ordering regressions |
| OGR-005, OGR-007 | `object_pack_fetch.cjs`, both PR publishers, and `object_pack_transport_git.test.cjs`; trusted-tree hydration, exact baselines, native validation, immutable transports, and policy-rejection cases |
| OGR-006 | `object_pack_limits.cjs` and compiler environment/container wiring; parser/default/boundary tests, publisher override rejection, deployed-runtime dependency checks, and `pkg/workflow/object_pack_limits_test.go` |
| OGR-008 | `create_pull_request_helpers.cjs`, handler recovery regressions, and fallback-command tests |

JavaScript paths are under `actions/setup/js/`. The bounded
[generation](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputGeneration.tla)
and [object-recovery](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputObjectRecovery.tla)
models check separate finite abstractions. Recovery models trusted limit validity,
independent publisher boundedness, and configurable finite attempt counts, with
negative controls for invalid settings and upload-controlled policy. They do not
prove Git parsing, descriptor traversal, actual byte/time thresholds, container
environment wiring, or implementation refinement.

##### Bundle Git Operations and Validation Baselines

**BGO-001 — Offline object inspection**: Bundle prerequisite checks, local import, and optional baseline ancestry/tree inspection MUST deny all Git transports, including promisor lazy downloads, using both `GIT_ALLOW_PROTOCOL=""` and `GIT_NO_LAZY_FETCH=1`. Missing local history or blobs MUST NOT implicitly deepen a shallow checkout, expand sparse-checkout patterns, or materialize missing remote objects. A local bundle MAY supply its own objects without changing this rule.

**BGO-002 — Explicit recovery authority**: `create_pull_request` and `push_to_pull_request_branch` MUST default `allow-full-history-fetch` to `false` and MUST accept only a literal boolean. Missing prerequisites MUST fail with checkout-provisioning guidance unless this handler's trusted configuration is exactly `true`. An agent request MUST NOT grant recovery authority. Opted-in recovery MAY use `--unshallow` or fetch-by-SHA and MUST warn that downloads have no byte limit. Depth, a SHA, and `blob:none` MUST NOT be described as byte bounds. A locally sufficient bundle MUST NOT trigger recovery.

**BGO-003 — Credential roles**: Recovery MUST use the handler-selected authorized repository and its credentials. For `push_to_pull_request_branch`, this is the validated PR head repository, including a configured automation fork; head credentials MUST be restored before baseline discovery and validation. For `create_pull_request`, recovery uses the target checkout's `origin`. Optional base metadata discovery MUST query only the target checkout's `origin` and use its credentials, not a temporarily installed fork-head token. REST comparisons MUST use the upstream repository client; Git credentials MUST NOT be assumed to authorize REST.

**BGO-004 — Pinned provenance and opt-in**: For unsigned bundle pushes, the handler MUST pin exactly one current base-branch SHA from an exact-ref, metadata-only `ls-remote` to preserve exact-tip recognition. It MUST NOT fetch the pinned object. Older-ancestor baseline discovery MUST be disabled by default and enabled only by literal `allow-merged-base-baseline: true` on `safe-outputs.push-to-pull-request-branch`. A locally proven merge of the exact pinned tip MUST bypass REST comparison discovery regardless of the opt-in. When older-ancestor discovery is enabled, a merge parent MAY be selected for size validation only when REST comparison with the pinned SHA as `base` and that parent as `head` reports `behind` or `identical`. Workflow-start SHAs, commit timestamps, and agent metadata MUST NOT substitute for pinned provenance. Parent preference MUST use topological ordering.

**BGO-005 — Bounded discovery**: Optional base metadata, ancestry, and merge-tree commands MUST have a 5-second process timeout, a 1 MiB limit per output stream, noninteractive authentication, and no shell interpolation. Each merge-parent/history scan MUST accept at most 100 records, using a 101st record to detect overflow before trusting a partial scan. Octopus-parent discovery MUST fall back rather than expand an unbounded argument list. REST comparison discovery MUST issue at most four requests, each with a 5-second abort deadline and automatic retries disabled. Only candidate-specific missing-parent responses (404) MAY continue within the remaining budget. Authorization, rate-limit, service, transport, timeout, and unknown failures MUST stop comparison discovery immediately.

**BGO-006 — Conservative fallback**: Timeouts, output overflow, missing required local objects, and unsupported merge-tree operations MUST NOT be treated as successful evidence; partial command output MUST NOT establish a baseline. An inconclusive exact-tip ancestry probe MAY proceed to independently bounded parent discovery without downloading the tip only when `allow-merged-base-baseline: true`. With older-ancestor discovery disabled, or when discovery is inconclusive, unavailable pinned metadata, history overflow, an unconfirmed ancestor, or inability to construct its validation tree MUST retain PR-head validation unless the exact pinned tip was locally proven. An optional baseline failure MUST NOT enable recovery downloads even when `allow-full-history-fetch` is true; that flag applies only to prerequisite recovery. Required file/history checks MUST NOT be skipped because optional discovery failed.

**BGO-007 — Separate size and protection provenance**: A validation-only merge tree MAY exclude confirmed ancestor content from patch-size and changed-content-size calculations when the required objects and ancestry are available locally. Only the exact pinned base tip MAY exempt its history and unmodified files from protected-file checks. A non-tip ancestor MUST retain PR-head-based protected-file and history checks, including changes later reverted in side-branch or agent commits. Reachability alone does not prove a historical base-branch state. Agent changes and conflict resolutions MUST remain subject to policy checks; unvalidated octopus merge resolutions MUST be rejected.

**BGO-008 — Safe failures and append-only delivery**: Optional discovery and recovery diagnostics MUST NOT expose raw remote errors, artifact contents, or credentials. Validation-only trees MUST NOT rebase or rewrite existing PR commits. Baseline selection MUST NOT change append-only push policy, signing defaults, or authorization of the destination repository.

**Conformance Evidence**:

| Requirements | Implementation / regression evidence |
|---|---|
| BGO-001–003 | `git_helpers.cjs`, `git_helpers.test.cjs`, and `bundle_transport.integration.test.cjs`: literal opt-in, scoped fork recovery, unchanged shallow markers and pack inventory, missing blobs still absent, and no optional fetches |
| BGO-004–006 | `push_to_pull_request_branch.cjs` and `push_to_pull_request_branch_comparisons.test.cjs`: disabled-by-default discovery, exact-tip compatibility, 100/101-record boundaries, 24-parent request caps, abort signals, real subprocess time/output limits, fixed diagnostics, and conservative fallback |
| BGO-007–008 | `push_to_pull_request_branch.test.cjs` and `push_to_pull_request_branch.integration.test.cjs`: exact-tip no-network path, advanced-base sizing, strict non-tip protection, A-add/B-remove side-branch imports, reverted changes, and unchanged PR refs on rejection |

Paths in this table are under `actions/setup/js/`. The bounded [Git-operation model](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputGit.tla) separates prerequisite recovery from optional discovery and size trust from protection trust. Synthetic negative controls and reachability witnesses check the abstraction, not Git internals, wall-clock guarantees, credential grants, or implementation refinement.

**Security Requirements**:

- Branch name sanitization (prevent injection). Producers and consumers MUST reject dash-only branch names before deriving transport paths or publishing, including in allow-empty mode. Adding a salt MUST NOT turn an empty normalized branch into a valid branch name.
- Patch content validation
- Size limits on commits
- `head-repo` MUST be either the same repository as `target-repo` or an explicitly configured automation-owned fork; arbitrary contributor forks MUST NOT be used as write targets
- Both `target-repo` and `head-repo` MUST be validated against the configured allowlist before any push or pull request API call
- When distinct upstream and head credentials are configured, implementations MUST use the least-privilege head-repository credential only for branch writes and the upstream credential only for upstream pull request management
- Steering issue reuse MUST validate that the activation output identifies an open issue in the workflow repository and not a pull request.
- Steering issue metadata MUST NOT be used as a checkout ref or otherwise change normal pull request branch handling.

**Required Permissions**:

*GitHub Actions Token*:

- `contents: write` - Branch creation and commit operations
- `pull-requests: write` - Pull request creation

**With `fallback-as-issue: true`** (default):

- `contents: write` - Branch creation and commit operations
- `issues: write` - Issue creation fallback when PR creation fails
- `pull-requests: write` - Pull request creation

*GitHub App* (if using `safe-outputs.github-app` or `safe-outputs.create-pull-request.github-app` configuration):

- `contents: write` - Branch creation and commit operations
- `pull-requests: write` - Pull request creation
- `metadata: read` - Repository metadata (automatically granted)

**Fork-Backed Pull Request Credential Roles**:

- **Upstream credential**: `pull-requests: write` on `target-repo`; `issues: write` is additionally required when `fallback-as-issue: true`
- **Head repository credential**: `contents: write` on `head-repo`

**With `fallback-as-issue: true`** (default):

- `contents: write` - Branch creation and commit operations
- `issues: write` - Issue creation fallback when PR creation fails
- `pull-requests: write` - Pull request creation
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Permission requirements vary based on `fallback-as-issue` configuration
- When `fallback-as-issue: true` (default), requires `issues: write` for fallback issue creation if PR creation fails
- When `fallback-as-issue: false`, only requires `contents: write` and `pull-requests: write`
- Fork-backed pull requests are supported only when `head-repo` is explicitly configured or defaults to `target-repo`; writes to arbitrary contributor forks are forbidden
- `push_to_pull_request_branch` follow-up support is limited to pull requests whose resolved head repository exactly matches the configured `head-repo` (or `target-repo` when `head-repo` is omitted)

---

### 7.2 System Types

System types are always available in every workflow. The types `noop`, `report-missing-tool`, `report-missing-data`, and `report-incomplete` are unconditionally enabled, while `create-issue` is conditionally auto-injected when no other safe output types are explicitly configured (see Section 4.3 for auto-injection rules). `noop` records completion when the agent has completed its assigned task without requiring another safe-output action. `report-incomplete` is reserved for cases in which the agent cannot complete or publish its assigned task because of a tool, authentication, permission, safe-output, essential-input/data, timeout, or other external blocker.

#### Type: noop

**Purpose**: Log workflow completion message for transparency.

**Default Max**: 1  
**Cross-Repository Support**: N/A (no external operations)  
**Mandatory**: Yes (always enabled, cannot be disabled)

**MCP Tool Schema**:

```json
{
  "name": "noop",
  "description": "Log a completion message indicating workflow finished successfully.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "message": {"type": "string", "description": "Completion message (default provided)"}
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Always Enabled**: Automatically registered in every workflow.
2. **Execution Order**: Always executes last for summary generation.
3. **No Side Effects**: Creates no GitHub resources.
4. **Transparency**: Provides clear indication of normal completion vs. error states.

**Invocation Decision Skips**:

For a top-level `skip-if-decision` aggregate of `deny`, the harness inside AWF
MUST suppress the otherwise eligible proposed agent invocation without counting
it as an executed attempt or retry. When safe-output recording is configured
and no terminal output exists, it MUST attempt to append a `noop` describing
the skipped invocation. It MUST NOT append a duplicate no-op when a terminal
output already exists, discard earlier task outputs, or remove incomplete
diagnostics. An append failure MUST be diagnosed without changing the advisory
decision into an agent invocation or independently failing the workflow.

An `allow`, all `unknown`, or an absent/empty question list MUST preserve the
deterministic execution path. API errors, timeouts, malformed responses, and
unavailable file evidence MUST NOT independently generate `noop` or
`report_incomplete`, trigger a decision retry, or suppress invocation.
Previously recorded failures and normal threat-detection and publication
policies MUST remain effective regardless of the decision recommendation.

`skip-if-decision` is experimental; nonempty lists emit a compiler warning,
and configuration and behavior may change without deprecation.

File imports MUST remain confined to the workspace or `/tmp/gh-aw/agent` and
use remaining byte budgets that include evidence metadata and escaping.
The complete serialized Decisions request MUST NOT exceed 400,000 UTF-8 bytes,
approximately 100,000 tokens at four bytes per token, not an exact token count.
Questions that exceed the remaining budget MUST abstain without transmission.

Before transmitting a question or its fresh, confined, size-limited `@file`
evidence, the evaluator MUST screen for configured secret values and common
credential patterns, including private keys, GitHub/AWS credentials, bearer
tokens, and sensitive key/value assignments. A match MUST withhold the entire
question and its evidence, record `unknown` with `sensitive_content_blocked`,
and preserve batching of other safe questions. If all questions are withheld,
neither proxy reflection nor a Decisions request is made. Question text,
reference names, and matched values MUST NOT appear in decision telemetry.

File evidence is supplied as JSON-escaped records containing a reference name,
byte count, and contents, preceded by a data-only directive outside the record.
Escaping prevents file text from structurally closing the record, but model
instructions are not a deterministic prompt-injection boundary: semantic
injection can still influence advisory decisions. Secret screening is also
heuristic; unknown or encoded secrets can evade detection, and benign examples
or sensitive-looking assignments can be withheld. These controls do not prove
that arbitrary files are safe to transmit or authorize publishing their data.

Decision outcomes, sanitized errors, latency, and avoided invocations MUST be
recorded separately as `harness.decision` unified-session evidence and audit
decision history. A decision-generated no-op is not a publication
authorization, independent proof of completed work, or proof of zero model
usage; decision requests remain subject to normal proxy usage accounting.

Regression evidence: `actions/setup/js/skip_if_decision.test.cjs`,
`harness_retry_runner.test.cjs`, and `shell_harness.test.cjs` cover abstention,
denied invocations, and no-op preservation; `unified_session.test.cjs` and
`pkg/cli/audit_decision_test.go` cover separate decision accounting.

**Configuration Parameters**:

- `max`: Operation limit (always 1; noop is registered as a singleton type)
- `message`: Default completion message (overridden by agent-provided message at invocation time)

**Security Requirements**:

- The `message` field MUST undergo content sanitization to prevent log injection
- The handler MUST NOT make any GitHub API calls
- The handler MUST NOT modify any workflow state or create side effects

**Required Permissions**:

*GitHub Actions Token*:

- No additional permissions required beyond base workflow permissions

*GitHub App* (if using `safe-outputs.github-app` configuration):

- No additional permissions required beyond base app installation

**Notes**:

- The `noop` type performs no GitHub API operations and requires no special permissions
- Only logs completion message to workflow output
- Always available regardless of permission configuration

---

### 7.3 Additional Safe Output Types

This section provides complete definitions for all remaining safe output types. Each follows the same format as Section 7.1 with full schemas, operational semantics, and permission requirements.

#### Type: comment_memory

**Purpose**: Persist structured memory in a managed issue or pull request comment using file-based editing and automatic synchronization.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

None. `comment_memory` MUST NOT be exposed as an agent-callable MCP tool when file-based comment-memory synchronization is active; see **Tool Exposure Model** and **Logical Operation Schema** below for the processor-side operation shape.

**Tool Exposure Model**:

- `comment_memory` is a safe output processor type.
- It MUST NOT be exposed as an agent-editable MCP tool when file-based comment-memory synchronization is active.
- The agent edits `/tmp/gh-aw/comment-memory/*.md` files directly; the processor synthesizes `comment_memory` operations from those files.

**Logical Operation Schema**:

```json
{
  "type": "comment_memory",
  "memory_id": "default",
  "body": "Markdown content loaded from /tmp/gh-aw/comment-memory/default.md"
}
```

**Operational Semantics**:

1. **Managed Marker**: Persisted comments use a code fence with the info string `gh-aw-comment-memory:<memory_id>`. Readers also accept the legacy `<gh-aw-comment-memory id="<memory_id>">...</gh-aw-comment-memory>` wrapper.
2. **Setup Extraction**: Pre-agent setup extracts marker content from GitHub comments into `/tmp/gh-aw/comment-memory/<memory_id>.md`.
3. **File-Based Editing**: Agent updates memory by editing files only; no direct `comment_memory` tool call is required.
4. **Automatic Sync**: Processor reads `*.md` files and upserts corresponding managed comments after agent execution.
5. **Temporary ID Rewrite**: If temporary IDs are resolved during processing, comment-memory content MUST recognize ordinary and Markdown-escaped or partially escaped references, remove only escapes immediately preceding `#` or `_` for lookup and output, and rewrite resolved references before final upsert. Unresolved references, malformed identifiers, and unrelated backslash escapes MUST remain unchanged; valid prefixes MUST NOT be rewritten.
6. **Precedence Rule**: If both an explicit `comment_memory` operation and a file-backed entry exist for the same `memory_id`, the explicit operation takes precedence.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `memory-id`: Default memory identifier when omitted in synthesized operations
- `target`: Target issue/PR selector (`triggering`, `*`, or explicit number)
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `footer`: Footer override
- `staged`: Staged mode override

**Security Requirements**:

- `memory_id` MUST be validated as `[A-Za-z0-9_-]+` with path traversal patterns rejected.
- Managed comment scan MUST be bounded by a maximum page limit.
- Privileged upsert selection MUST require a matching memory marker, a framework provenance marker outside editable memory, and an eligible author under [GP5d](#gp5d-authenticated-author-and-bot-validation). If no eligible comment exists, the handler MUST create a new managed comment without updating or importing History from an ineligible candidate.
- Framework history/provenance discovery MUST exclude tagged fenced memory and legacy XML memory payloads. Imported history links MUST match the execution server and repository's Actions run URL prefix with a positive numeric run ID; labels MUST be rebuilt from validated run IDs rather than copied from comment text.
- Materialized comment-memory files MUST enforce a per-file cap of 16 KiB and an aggregate cap of 48 KiB during setup.
- Body content MUST undergo sanitization and comment size/mention/link limit validation before upsert.
- Cross-repository targets MUST be validated against `allowed-repos`.
- Only content within the managed fence or legacy wrapper is treated as editable memory; footer and provenance text outside it MUST NOT be imported into editable files.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Managed comment create/update operations on issues and pull requests

*GitHub App*:

- `issues: write` - Managed comment create/update operations
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: update_issue

**Purpose**: Modify existing issue properties (title, body, state, labels, assignees, milestone) or upsert issue artifacts.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "update_issue",
  "description": "Update an existing GitHub issue's status, title, body, labels, assignees, or milestone. Only the fields you specify will be updated; other fields remain unchanged.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "status": {"type": "string", "enum": ["open", "closed"], "description": "New issue status"},
      "title": {"type": "string", "description": "New issue title"},
      "body": {"type": "string", "description": "New issue body in Markdown"},
      "issue_number": {"type": ["number", "string"], "description": "Issue number to update"},
      "operation": {
        "type": "string",
        "enum": ["replace", "append", "prepend", "replace-island"],
        "description": "Body update mode (defaults to the workflow-configured operation, or append)"
      },
      "labels": {"type": "array", "items": {"type": "string"}, "description": "Replacement label list"},
      "assignees": {"type": "array", "items": {"type": "string"}, "description": "Replacement assignee list"},
      "milestone": {"type": ["number", "string"], "description": "Milestone number (null to clear)"},
      "artifacts": {
        "type": "array",
        "description": "Create or update artifacts by exact sanitized name",
        "items": {
          "type": "object",
          "required": ["name"],
          "oneOf": [{"required": ["body"]}, {"required": ["path"]}],
          "properties": {
            "name": {"type": "string", "minLength": 1},
            "type": {"type": "string", "enum": ["generic", "link", "plan", "embedded_html"], "default": "generic"},
            "body": {"type": "string", "minLength": 1},
            "path": {"type": "string", "minLength": 1, "pattern": "^/"}
          },
          "additionalProperties": false
        }
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Partial Updates**: Only fields explicitly provided are modified; omitted fields are unchanged.
2. **Body Operation Modes**: The effective body operation MUST be selected in this order:
   1. the agent-supplied `operation`, when present;
   2. the workflow-configured `safe-outputs.update-issue.operation`, when present;
   3. `append`, when neither value is present.

   The permitted values are `replace`, `append`, `prepend`, and
   `replace-island`. `replace` overwrites the entire body; `append` and
   `prepend` add content with a separator; `replace-island` updates a
   run-specific section. The selected operation applies only when body updates
   are enabled and the request includes `body`. If body updates are disabled or
   no body is supplied, the implementation MUST leave the existing body
   unchanged and MUST NOT perform a body operation.
3. **Label Validation**: Provided labels must exist in the repository; non-existent labels cause failure.
4. **Assignee Resolution**: Assignees must have repository access; invalid usernames cause failure.
5. **Cross-Repository**: When `target-repo` is configured, operates on that repository (must be in `allowed-repos`).
6. **Artifact Inputs**: `artifacts` alone MUST be sufficient for an update. Artifact shape validation, unprivileged path resolution, sanitization, and pre- and post-sanitization byte limits MUST follow the `create_issue` artifact requirements. Artifact limits apply per call, not to the total artifacts already on the issue. Invalid input MUST fail before any issue or artifact writes.
7. **Artifact Upserts**: The processor MUST list all artifact pages on the authorized target issue, using explicit page numbers until a short page is returned because this API does not provide Link headers. It MUST match exact, case-sensitive sanitized names, PATCH the lowest-numbered matching artifact to add a version, or POST for a new name. Names created earlier in the same call MUST participate in matching. PATCH MUST send only name and body; an existing artifact's type MUST NOT be changed. Type mismatches MUST fail before any artifact writes, preventing Markdown-sanitized content from entering an existing HTML artifact.
8. **Artifact Failures**: Failed attachment or update MUST report failure with the target issue number, URL, and completed artifact count. Earlier writes MUST NOT be rolled back or cause the whole issue update to be retried. Staged mode MUST validate inputs without invoking artifact APIs.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `operation`: Default body update mode. MUST be one of `replace`, `append`,
  `prepend`, or `replace-island`; invalid values MUST be rejected during
  workflow configuration validation.
- `staged`: Staged mode override

Artifact limits use the same parsing and defaults as `create-issue`: `max-issue-artifacts` is an integer (default: 10; non-positive disables artifacts), and `max-issue-artifact-size` is positive integer bytes or a human-friendly size (default: `1mb`, 1048576 UTF-8 bytes). The compiler MUST emit `max_issue_artifacts` and normalized integer `max_issue_artifact_size`.

**Security Requirements**:

- Title and body MUST undergo full content sanitization before modification
- Label values MUST be validated against repository labels before application
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- Issue number MUST be validated as a positive integer belonging to the target repository

**Target Authorization**:

**UI-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**UI-002**: For `target: "triggering"`, the processor MUST use only the issue number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`.

**UI-003**: For a fixed numeric `target`, the processor MUST use the configured issue number and MUST ignore any conflicting agent-supplied `issue_number`.

**UI-004**: Only `target: "*"` MAY select an issue from the agent-supplied `issue_number`.

**UI-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue modification operations

*GitHub App*:

- `issues: write` - Issue modification operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Only specified fields are updated; unspecified fields remain unchanged
- Same permissions as `create_issue`

---

#### Linear connector effects

The former `linear_create_issue`, `linear_add_comment`, and
`linear_update_issue` handlers are removed. Linear operations are declarations
in an imported, editable Markdown connector and run through the shared
connector runtime. See [Connectors](/gh-aw/reference/connectors/#linear) for the
authoritative credential, resource, typed-input, staging, and migration contract.

---

#### Type: close_issue

**Purpose**: Close issues with closing comment explaining resolution.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "close_issue",
  "description": "Close a GitHub issue with a closing comment explaining the resolution or reason for closing.",
  "inputSchema": {
    "type": "object",
    "required": ["body"],
    "properties": {
      "body": {"type": "string", "description": "Closing comment explaining the resolution"},
      "issue_number": {
        "type": ["number", "string"],
        "description": "Issue number to close. If omitted, closes the issue that triggered this workflow."
      },
      "duplicate_of": {
        "type": ["number", "string"],
        "description": "Issue number or URL of the canonical original issue when closing as a duplicate. Accepts: bare number (123), #-prefixed number (#123), owner/repo#number reference, or full GitHub issue URL. When provided together with state_reason: duplicate, creates a native GitHub duplicate relationship."
      }
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above reflects the default configuration (`allow-body: true`). When `allow-body: false` is configured, the `body` field MUST be removed from the `required` array at compile time and the tool description MUST be amended with the additional constraint: "Closing comments are disabled: do not include a body field."

**Operational Semantics**:

1. **Comment First**: A closing comment is posted before the issue state is changed to `closed`.
2. **Context Resolution**: When `issue_number` is omitted, resolves from the workflow trigger context.
3. **Idempotent Comment**: If the issue is already closed, the closing comment is still posted.
4. **Cross-Repository**: When `target-repo` is configured, operates on that repository (must be in `allowed-repos`).
5. **Footer Injection**: Appends attribution footer to the closing comment when configured.
6. **Body Suppression**: When `allow-body` is `false`, the handler MUST NOT post a closing comment. Any `body` value provided by the agent SHALL be discarded before the close operation is executed. The implementation MUST log a warning if a non-empty `body` value was discarded.
7. **Issue-Intent Close**: When issue-intent metadata is present, the handler MUST submit the close through the issue-intent endpoint. If that request is rejected or otherwise fails, the safe-output item MUST fail and the handler MUST NOT retry through the legacy close endpoint, except for HTTP 404 or 501 responses, which MAY use the legacy endpoint as an availability fallback.
8. **Native Duplicate Marking**: When `duplicate_of` is provided and `state_reason` is `duplicate`, the handler SHALL call the GitHub `markAsDuplicate` GraphQL mutation to create a native "marked this as a duplicate of #X" timeline event. If the mutation fails (e.g., missing permissions or invalid reference), a warning is logged and the close operation continues. The `duplicate_of` value MUST be parsed and resolved to a valid issue node ID before calling the mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `footer`: Footer override
- `staged`: Staged mode override
- `allow-body`: Controls whether the agent MAY include a closing comment body. When set to `false`, the handler MUST NOT post a closing comment; any `body` field emitted by the agent SHALL be discarded and the implementation MUST log a warning if a non-empty value was discarded. The `body` field MUST be removed from the MCP tool's `required` array at compile time and the tool description MUST be amended with the constraint "Closing comments are disabled: do not include a body field." Defaults to `true`.

**Security Requirements**:

- The closing comment body MUST undergo full content sanitization
- Issue number MUST be validated as a positive integer belonging to the target repository
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- The handler MUST verify the caller has `issues: write` permission before executing
- The `duplicate_of` canonical issue reference MUST be resolved and validated before the GraphQL mutation is called; an unparseable value MUST be logged and skipped rather than causing an error

**Target Authorization**:

**CI-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**CI-002**: For `target: "triggering"`, the processor MUST use only the issue number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`.

**CI-003**: For a fixed numeric `target`, the processor MUST use the configured issue number and MUST ignore any conflicting agent-supplied `issue_number`.

**CI-004**: Only `target: "*"` MAY select an issue from the agent-supplied `issue_number`.

**CI-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**CI-006**: When issue-intent metadata is present, a non-404/non-501 failure from the issue-intent close request MUST fail the safe-output item and MUST NOT invoke the legacy close endpoint.

**CI-007**: The handler MAY invoke the legacy close endpoint only when the issue-intent close request returns HTTP 404 or 501, indicating that the intent endpoint may be unavailable.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue state modification and comment creation

*GitHub App*:

- `issues: write` - Issue state modification and comment creation
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: link_sub_issue

**Purpose**: Create native GitHub parent-child relationships between issues.

**Default Max**: 1  
**Cross-Repository Support**: Yes (restricted)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "link_sub_issue",
  "description": "Link an issue as a sub-issue of a parent issue, establishing a parent-child relationship.",
  "inputSchema": {
    "type": "object",
    "required": ["parent_issue_number", "sub_issue_number"],
    "properties": {
      "parent_issue_number": {
        "type": ["number", "string"],
        "description": "The parent issue number to link the sub-issue to"
      },
      "sub_issue_number": {
        "type": ["number", "string"],
        "description": "The issue number to link as a sub-issue of the parent"
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Native Sub-Issue Linking**: Uses GitHub's native sub-issue relationship API, not task list insertion.
2. **Bidirectional Navigation**: Creates navigable links from parent to child and child to parent.
3. **Limit Enforcement**: Enforces maximum sub-issue count (default: 50) per parent issue.
4. **Validation**: Both parent and sub-issue numbers must exist in the same repository.
5. **Same Repository Only**: Cross-repository sub-issue linking is not supported.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number. Controls the **parent** issue; `sub_issue_number` is always agent-supplied.
- `target-repo`: Default repository for numeric issue references
- `allowed-repos`: Additional allowed repository patterns
- `staged`: Staged mode override

**Security Requirements**:

- Both `parent_issue_number` and `sub_issue_number` MUST be validated as positive integers
- Both issue numbers MUST exist in the target repository before modification
- The handler MUST enforce the maximum sub-issue count limit to prevent unbounded growth
- Cross-repository operations MUST be rejected; only same-repository linking is permitted
- The effective parent and sub-issue numbers, after applying `target`, MUST be validated as different; implementations MUST NOT rely solely on comparing the raw agent-supplied `parent_issue_number` to `sub_issue_number` before `target` is applied
- After temporary-ID resolution and parent target selection, the effective parent and sub-issue MUST belong to the same repository, which MUST match the default `target-repo` or a pattern in `allowed-repos`, before any issue read, parent lookup, or link mutation. Two temporary IDs resolving to the same repository do not establish authorization.
- Unresolved parent IDs MUST defer only when `target: "*"` selects that parent; fixed and triggering targets MUST ignore agent parent IDs, including unresolved or disallowed mappings. Unresolved sub-issue IDs MAY defer, and every retry MUST revalidate the resolved repository.

**Target Authorization**:

**LSI-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**LSI-002**: For `target: "triggering"`, the processor MUST use only the parent issue number from trusted triggering-event context and MUST ignore any agent-supplied `parent_issue_number`.

**LSI-003**: For a fixed numeric `target`, the processor MUST use the configured parent issue number and MUST ignore any conflicting agent-supplied `parent_issue_number`.

**LSI-004**: Only `target: "*"` MAY select the parent issue from the agent-supplied `parent_issue_number`.

**LSI-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**LSI-006**: After applying parent target selection and resolving temporary IDs, the handler MUST authorize the effective same-repository parent/sub-issue pair against the default `target-repo` or `allowed-repos` patterns before any API access. Deferred retries and staged mode MUST preserve this check.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue body modification for task list entries

*GitHub App*:

- `issues: write` - Issue body modification for task list entries
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Creates bidirectional navigation links between parent and child issues
- Enforces maximum sub-issue count limit (default: 50)

---

#### Type: create_discussion

**Purpose**: Create GitHub discussions for announcements, Q&A, reports, or community conversations.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_discussion",
  "description": "Create a GitHub discussion for announcements, Q&A, reports, status updates, or community conversations.",
  "inputSchema": {
    "type": "object",
    "required": ["title", "body"],
    "properties": {
      "title": {"type": "string", "description": "Discussion title"},
      "body": {"type": "string", "description": "Discussion body in Markdown"},
      "category": {
        "type": "string",
        "description": "Discussion category by name, slug, or ID. Defaults to first available category."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Category Resolution**: Category is resolved by name, slug, or ID; defaults to the first available category if omitted.
2. **Fallback Behavior**: When repository discussions are disabled, falls back to creating an issue if `issues: write` is available.
3. **Footer Injection**: Appends attribution footer to the discussion body when configured.
4. **Cross-Repository**: When `target-repo` is configured, creates in that repository (must be in `allowed-repos`).
5. **Temporary ID Support**: Supports `temporary_id` field for referencing before creation.
6. **Body Length Guard**: When `min-body-length` is configured, discussion creation is rejected if the body is shorter than the configured minimum.
7. **Agent Label Filtering**: Apply the same `allowed-labels` rules as `create_issue`. Staged previews MUST report the filtered label set.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `category`: Default discussion category
- `title-prefix`: Prepend to titles
- `min-body-length`: Minimum required body length (characters, before footer/metadata)
- `allowed-labels`: Optional exact-name and simple-glob allowlist applied only to agent-supplied labels
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `footer`: Footer override
- `staged`: Staged mode override

**Security Requirements**:

- Title and body MUST undergo full content sanitization before creation
- Category MUST be validated as an existing category in the target repository
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Fallback issue creation when discussion creation fails
- `discussions: write` - Discussion creation operations

*GitHub App*:

- `discussions: write` - Discussion creation operations
- `issues: write` - Fallback issue creation when discussion creation fails
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Includes `issues: write` for fallback-to-issue functionality
- If discussion categories are not enabled, may fall back to creating an issue

---

#### Type: update_discussion

**Purpose**: Modify existing discussion title or body.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "update_discussion",
  "description": "Update an existing GitHub discussion's title or body. Only the fields you specify will be updated.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "title": {"type": "string", "description": "New discussion title"},
      "body": {"type": "string", "description": "New discussion body in Markdown"},
      "discussion_number": {
        "type": ["number", "string"],
        "description": "Discussion number to update. Required when workflow target is '*'."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Partial Updates**: Only fields explicitly provided are modified; omitted fields are unchanged.
2. **Target Resolution**: The configured `target` governs selection according to the [discussion target policy](#discussion-target-policy); a message number is not an implicit override.
3. **Cross-Repository**: When `target-repo` is configured, operates on that repository (must be in `allowed-repos`).
4. **GraphQL-Based**: Uses GitHub GraphQL API for discussion updates as the REST API does not support discussion modification.
5. **Wildcard Target Requirement**: When `safe-outputs.update-discussion.target` is `"*"`, requests MUST include `discussion_number`.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), a fixed discussion number, or `"*"` for agent-selected discussions
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `staged`: Staged mode override

##### Discussion target policy

Both `update_discussion` and `close_discussion` MUST enforce this policy before discussion API calls, including closing comments:

| Configured `target` | Effective discussion |
|---|---|
| Omitted or `"triggering"` | The discussion in the trusted effective invocation context; ignore message `discussion_number`. |
| Fixed number | The configured discussion number; ignore message `discussion_number`. |
| `"*"` | Require message `discussion_number`, resolving a supported temporary ID before execution. |

Triggering context MUST use the shared invocation-context resolver, including supported routed `workflow_dispatch` calls carrying discussion context in `aw_context`. This changes discussion-number resolution, not repository authorization. Without discussion context, the MCP egress handler MUST reject a triggering operation even when a message supplies a number; guidance MUST require configuring `target: "*"` for arbitrary selection. Wildcard requests without a number MUST also be rejected at egress.

Ignored message targets MUST NOT cause temporary-ID deferral. Effective unresolved wildcard targets MUST defer before external authorization, then resolve and bind their target on retry. With external authorization enabled, triggering resolution MUST be frozen before the authority wait and reused during execution as specified under [safe-output invocation authorization](#safe-output-invocation-authorization).

Conformance tests MUST cover both handlers, fixed/default/explicit-triggering/wildcard selectors, missing and routed context, ignored temporary IDs, wildcard deferral, and mutation of live context during authorization. The bounded [`SafeOutputTargetAuthorization.tla`](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputTargetAuthorization.tla) model checks these selection boundaries and repository-dispatch authorization with synthetic negative controls; it is not a proof of runtime refinement.

**Security Requirements**:

- Title and body MUST undergo full content sanitization before modification
- Discussion number MUST be validated as a positive integer belonging to the target repository
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- At least one of `title` or `body` MUST be provided; empty updates MUST be rejected

**Required Permissions**:

*GitHub Actions Token*:

- `discussions: write` - Discussion modification operations

*GitHub App*:

- `discussions: write` - Discussion modification operations
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: close_discussion

**Purpose**: Close discussions with resolution reason and closing comment.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "close_discussion",
  "description": "Close a GitHub discussion with a resolution comment and optional reason.",
  "inputSchema": {
    "type": "object",
    "required": ["body"],
    "properties": {
      "body": {"type": "string", "description": "Closing comment explaining why the discussion is being closed"},
      "reason": {
        "type": "string",
        "enum": ["RESOLVED", "DUPLICATE", "OUTDATED", "ANSWERED"],
        "description": "Resolution reason"
      },
      "discussion_number": {
        "type": ["number", "string"],
        "description": "Discussion number to close. Required and honored only when workflow target is '*'."
      }
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above reflects the default configuration (`allow-body: true`). When `allow-body: false` is configured, the `body` field MUST be removed from the `required` array at compile time and the tool description MUST be amended with the additional constraint: "Closing comments are disabled: do not include a body field."

**Operational Semantics**:

1. **Comment First**: A closing comment is posted before the discussion state is changed to `closed`.
2. **Resolution Reason**: Optional reason (`RESOLVED`, `DUPLICATE`, `OUTDATED`, `ANSWERED`) is recorded via GraphQL API.
3. **Target Resolution**: Apply the [discussion target policy](#discussion-target-policy), including egress validation, wildcard-only message selection and deferral, and frozen triggering resolution under external authorization.
4. **Idempotent Comment**: If the discussion is already closed, the closing comment is still posted.
5. **Cross-Repository**: When `target-repo` is configured, operates on that repository (must be in `allowed-repos`).
6. **Body Suppression**: When `allow-body` is `false`, the handler MUST NOT post a closing comment. Any `body` value provided by the agent SHALL be discarded before the close operation is executed. The implementation MUST log a warning if a non-empty `body` value was discarded.
7. **Required Category**: When `required-category` is configured, the handler MUST resolve the discussion category and require either an exact category ID match or a case-insensitive match against the category name or slug. A mismatch MUST fail before posting a closing comment or changing discussion state, including in staged mode. The handler MUST obtain the category ID, name, and slug when validating the requirement.
8. **Staged Preview**: When `required-category` is configured, a protected staged preview MUST validate the category without requesting external authorization or mutating the discussion.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), a fixed discussion number, or `"*"` for agent-selected discussions
- `required-category`: Optional exact category ID, or case-insensitive category name or slug that MUST match before closing
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `footer`: Footer override
- `staged`: Staged mode override
- `allow-body`: Controls whether the agent MAY include a closing comment body. When set to `false`, the handler MUST NOT post a closing comment; any `body` field emitted by the agent SHALL be discarded and the implementation MUST log a warning if a non-empty value was discarded. The `body` field MUST be removed from the MCP tool's `required` array at compile time and the tool description MUST be amended with the constraint "Closing comments are disabled: do not include a body field." Defaults to `true`.

**Security Requirements**:

- The closing comment body MUST undergo full content sanitization
- Discussion number MUST be validated as a positive integer belonging to the target repository
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- The `reason` field MUST be validated against the allowed enum values before submission
- When `required-category` is configured, category validation MUST occur before commenting or closing
- Category mismatch MUST fail closed and MUST NOT cause a closing comment or discussion mutation

**Required Permissions**:

*GitHub Actions Token*:

- `discussions: write` - Discussion state modification and comment creation

*GitHub App*:

- `discussions: write` - Discussion state modification and comment creation
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: update_pull_request

**Purpose**: Modify existing pull request title, body, state, base branch, or draft status.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "update_pull_request",
  "description": "Update an existing GitHub pull request's title or body, or update its branch. At least one of title, body, or update_branch=true is required.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "title": {"type": "string", "description": "New pull request title (always replaced)"},
      "body": {"type": "string", "maxLength": 65536, "description": "Pull request body in Markdown"},
      "operation": {"type": "string", "enum": ["replace", "append", "prepend", "replace-island"], "description": "How to apply body (default: replace)"},
      "update_branch": {"type": "boolean", "description": "Update the PR branch with the latest base branch changes; only true is meaningful"},
      "draft": {"type": "boolean", "description": "Draft state of the pull request"},
      "pull_request_number": {"type": ["number", "string"], "description": "Canonical target pull request number"},
      "pr_number": {"type": ["number", "string"], "description": "Alias for pull_request_number"},
      "pr": {"type": ["number", "string"], "description": "Alias for pull_request_number"}
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Required Change**: The MCP server MUST reject (error code -32602) an operation that provides none of a non-empty `title`, a `body`, or `update_branch: true`. `update_branch: false` is equivalent to omission.
2. **Target Resolution**: The target pull request is resolved from `target` configuration (`"triggering"` by default, `"*"`, or a fixed number). With `target: "*"`, requests MUST include one of `pull_request_number`, `pr_number`, or `pr`.
3. **Body Operations**: `replace` (default) overwrites the body; `append` and `prepend` add content with a separator; `replace-island` replaces only the run-specific section. The processor reads the current body before applying any operation other than `replace`. `title` is always replaced.
4. **Branch Update**: When `update_branch` is true (agent-supplied or configured), the processor updates the pull request branch with the latest base branch changes before applying other updates. If the endpoint reports that updating a stacked pull request branch is unsupported, the processor falls back to a stack sync unless `sync-stack: false`.
5. **Field Gating**: `title: false` or `body: false` configuration disables updating that field.
6. **Staged Mode**: In staged mode, the processor previews the update without calling the GitHub API.
7. **Filter Evaluation**: Before any update mutation, the processor MUST fetch the live pull request and require every configured `required-author`, `required-labels`, and `required-title-prefix` filter. `required-author` comparisons MUST be case-insensitive against the live GitHub author login. An `app/<slug>` value MUST match a GitHub API user whose type is `Bot` and whose login is `<slug>[bot]`. If the author is absent or any filter does not match, the processor MUST return an unsuccessful skipped result and MUST NOT invoke an update API.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `title`: Allow title updates (default: `true`)
- `body`: Allow body updates (default: `true`)
- `operation`: Default body operation (default: `replace`)
- `update-branch`: Update the PR branch before other updates (default: `false`)
- `sync-stack`: Allow the stacked-PR stack-sync fallback (default: `true`)
- `required-author`: GitHub login that must have opened the pull request; comparisons are case-insensitive, and `app/<slug>` requires a GitHub App bot with login `<slug>[bot]`
- `required-labels`, `required-title-prefix`: Only update pull requests matching all required labels and the title prefix

**Security Requirements**:

- `title` and `body` undergo full sanitization and length limits (title 256 characters, body 65536 characters)
- Target authorization is enforced at runtime; agent-supplied pull request numbers are ignored unless `target` is `"*"`
- `required-author`, required-label, and title-prefix filters MUST be evaluated against the live pull request before any mutation; an absent or mismatched author MUST cause the operation to be skipped without invoking an update API
- Cross-repo validation against `allowed-repos`

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Pull request modification operations

*GitHub App*:

- `pull-requests: write` - Pull request modification operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Only specified fields are updated; unspecified fields remain unchanged
- Base branch changes are validated for safety
- When `safe-outputs.update-pull-request.target` is `"*"`, requests MUST include at least one of `pull_request_number`, `pr_number`, or `pr`; `pull_request_number` is the canonical field.

---

#### Type: close_pull_request

**Purpose**: Close pull requests WITHOUT merging, with closing comment.

**Default Max**: 10  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "close_pull_request",
  "description": "Close a pull request WITHOUT merging, adding a closing comment.",
  "inputSchema": {
    "type": "object",
    "required": ["body"],
    "properties": {
      "body": {"type": "string", "maxLength": 65536, "description": "Closing comment explaining why the PR is closed"},
      "pull_request_number": {"type": ["number", "string"], "description": "Pull request to close; required when target is \"*\""}
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Target Resolution**: The target pull request is resolved from `target` configuration (see Target Authorization).
2. **Filters**: The processor fetches the pull request and skips it when `required-labels` or `required-title-prefix` do not match.
3. **Comment**: The processor posts the sanitized closing comment, using the agent `body` or the configured `comment` default. When `allow-body: false`, any agent `body` is discarded with a warning and the pull request is closed without a comment.
4. **Close**: The processor sets the pull request state to `closed` without merging. An already-closed pull request still receives the comment and is reported as `alreadyClosed`.
5. **Staged Mode**: In staged mode, the processor previews the close without mutating GitHub state.

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`, `required-title-prefix`: Only close pull requests matching all required labels and the title prefix
- `comment`: Default closing comment when the agent supplies no `body`
- `allow-body`: When `false`, discard agent-supplied `body` and close without a comment

**Target Authorization**:

**CPR-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**CPR-002**: For `target: "triggering"`, the processor MUST use only the pull request number from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.

**CPR-003**: For a fixed numeric `target`, the processor MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.

**CPR-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`.

**CPR-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The closing comment undergoes full sanitization before posting
- Target authorization (CPR-001 through CPR-005) is enforced at runtime before any mutation
- Label and title-prefix filters are evaluated against the live pull request
- Cross-repo validation against `allowed-repos`
- The operation MUST NOT merge the pull request

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Pull request state modification and comment creation

*GitHub App*:

- `pull-requests: write` - Pull request state modification and comment creation
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Higher default max (10) enables bulk PR cleanup operations
- Does NOT merge changes - use GitHub's merge functionality for that
- When `safe-outputs.close-pull-request.target` is `"*"`, requests MUST include `pull_request_number`.

---

#### Type: approve_workflow_run

**Purpose**: Approve a workflow run in the "action required" state.

**Default Max**: 1
**Cross-Repository Support**: No
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "approve_workflow_run",
  "description": "Approve a GitHub Actions workflow run awaiting required approval.",
  "inputSchema": {
    "type": "object",
    "required": ["run_id"],
    "properties": {
      "run_id": {
        "type": ["number", "string"],
        "description": "Positive integer workflow run ID from /actions/runs/<run_id>."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Input Validation**: `run_id` MUST be a positive safe integer.
2. **Staged Preview**: When `staged` is true, the handler MUST return a preview without reading GitHub state or consuming the configured max limit.
3. **Eligibility**: Before approval, the handler MUST fetch the run and verify `event` is `pull_request`, the `pull_requests` array is non-empty, and the run is still awaiting approval. A run is awaiting approval when its `status` is `action_required` or `waiting`, or when its `conclusion` is `action_required`. A run that is no longer awaiting approval MUST be reported as a skipped no-op rather than a failure, because it is a benign race with a concurrent approval.
4. **Allowed Workflows**: The handler MUST fetch the workflow metadata and permit the run only when the workflow filename matches an `allowed-workflows` wildcard pattern. It MUST compare filenames rather than paths and MUST treat `.yml` and `.yaml` extensions as equivalent.
5. **Authorization**: A run is eligible only when every associated pull request is either the pull request that triggered the workflow or is listed in `allowed-pull-requests`. This permits all pending workflow runs for the triggering or explicitly allowed pull requests without authorizing mixed runs that include another pull request.
6. **Head Repositories and Events**: The handler MUST reject `pull_request_target` events. It MUST resolve the head repository of every associated pull request and reject the run unless each head repository is the current repository or matches an `allowed-repos` entry. A pull request whose head repository is unavailable or cannot be resolved MUST be rejected.
7. **Complete, Revision-Bound Protected-File Validation**: The handler MUST require
   `run.head_sha` to be a nonempty string. For every pull request associated with
   the run, it MUST fetch the pull request head SHA and require it to equal
   `run.head_sha` before listing changed files. The handler MUST retrieve the
   complete paginated changed-file result and MUST reject approval unless the
   result is an array, every `filename` is a string, every present
   `previous_filename` is a string, and the number of returned files equals the
   pull request's `changed_files` count. The handler MUST evaluate both
   `filename` and every nonempty `previous_filename` against the protected-file
   rules. After listing files and before the protection decision, it MUST re-fetch
   each pull request head and reject approval if any head SHA differs from the
   previously evaluated SHA or from `run.head_sha`. Missing, malformed, truncated, or
   revision-mismatched file evidence MUST fail closed. This includes pull
   requests whose changed-file count exceeds the available listing limit.
   `protected-files.exclude` MAY remove specific filenames or path prefixes from
   the default protected set.
8. **Execution**: Only after all preceding checks, including complete
   revision-bound protected-file validation, pass MAY the handler invoke GitHub's
   workflow-run approval API and consume one max-count slot.
9. **Comment**: After a successful approval, when `comment` is not explicitly false, the handler MUST post a comment on each pull request associated with the approved run announcing the workflow run has started, linking to the run's HTML URL, and including the standard generated attribution footer. Comment posting failures MUST be logged as warnings and MUST NOT fail the approval.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `allowed-repos`: Repository slugs (wildcards supported) whose pull requests may be approved, in addition to the current repository which is always allowed (default: current repository only)
- `comment`: Post a comment on the associated pull request(s) announcing the run has started (default: true)
- `staged`: Preview without a GitHub API call or max-count consumption
- `github-token`: Explicit external token for this handler or inherited from `safe-outputs.github-token`
- `github-app`: GitHub App configuration that mints a handler-scoped token
- `allowed-workflows`: Required list of workflow filename wildcard patterns. `.yml` and `.yaml` are normalized before matching.
- `allowed-pull-requests`: Additional authorized pull request numbers as strings or an expression resolving to a list
- `protected-files.exclude`: Filenames or path prefixes to remove from the default protected-file set

**Security Requirements**:

- Live approvals MUST use an explicit external `github-token` or a GitHub App token; implementations MUST NOT use the default `github.token`.
- The handler MUST reject `pull_request_target` events, and associated pull requests whose head repository is neither the current repository nor listed in `allowed-repos`.
- The handler MUST reject a run that is not a pull request run, is not from an allowed workflow, has any associated pull request that is not authorized, lacks a nonempty `head_sha`, has a head SHA that does not match every associated pull request, has missing or incomplete changed-file evidence, has a changed-file count exceeding the available listing limit, or has modified protected files, including through a protected rename source path. The handler MUST revalidate the associated pull request head after changed-file inspection and MUST reject approval if that revision changed. A run that is no longer awaiting approval MUST be skipped rather than rejected as a failure.
- The handler MUST be classified as an Abort type for warn-mode threat-detection failures.

**Required Permissions**:

*GitHub Actions Token*:

- `actions: write` - Workflow-run approval
- `pull-requests: write` - Posting the run-started comment (when `comment` is enabled, the default); `pull-requests: read` is sufficient when `comment: false`

*GitHub App*:

- `actions: write` - Workflow-run approval
- `pull-requests: write` - Posting the run-started comment (when `comment` is enabled, the default); `pull-requests: read` is sufficient when `comment: false`
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: merge_pull_request

**Purpose**: Merge pull requests only when configured policy gates pass.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "merge_pull_request",
  "description": "Experimental: merge into an unprotected, non-default branch with an open upstream PR after workflow-owned policy gates pass. CI and affirmative approval are required only when configured. Execution is bound to the evaluated head SHA.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "pull_request_number": {
        "type": ["number", "string"],
        "description": "Pull request number to merge. Supports numeric values or temporary IDs from prior safe-output operations. If omitted, uses triggering pull request context."
      },
      "merge_method": {
        "type": "string",
        "enum": ["merge", "squash", "rebase"]
      },
      "commit_title": {"type": "string"},
      "commit_message": {"type": "string"},
      "repo": {
        "type": "string",
        "description": "Target repository in owner/repo format."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Repository/PR Resolution**: Resolves target repository and pull request from context or explicit input.
2. **Idempotency**: Returns success immediately when the pull request is already merged; no further gates are evaluated.
3. **Mergeability Check**: Validates pull request is mergeable and not draft/conflicted.
4. **Policy Gates**: Enforces required checks, review decision, unresolved review thread gating, label constraints, and source branch constraints.
5. **Base Branch Protection**: Refuses merges when the target base branch is protected or is the repository default branch.
6. **Target Branch Open PR**: When the target base branch is neither protected nor the repository default, refuses merges when that branch does not have an associated open pull request (i.e. no open PR exists with that branch as its head/source branch). This gate enforces the PR-chain model (e.g. `release/1.0 → main`) as a hard invariant; no opt-out is provided. Only intra-repository PR chains are matched — fork-sourced upstream PRs are not considered. If your workflow does not follow this model, use a custom merge step instead.
7. **Revision Binding**: The merge API MUST receive the evaluated head SHA as `sha`. A mismatch MUST fail without retrying the merge; another request requires fresh evaluation.
8. **Complete Review Evidence**: Missing PR/thread data, invalid review decisions, missing thread resolution flags, malformed pagination, repeated continuation cursors, or a head revision different from the evaluated SHA MUST block merging. Individual reviews MUST be evaluated even without an approver allowlist; any reviewer's latest effective `CHANGES_REQUESTED` review MUST block merging. A null aggregate review decision MUST NOT override an individual objection and is not affirmative approval.
9. **Final Revalidation**: Before either execution or a staged preview, re-read PR policy fields, target branch policy, the open upstream PR, reviews, configured approvals, and required checks. Changed policy evidence or non-passing checks MUST block the operation. Only the head SHA is enforced atomically by GitHub; other mutable policy state retains a race window after these reads.
10. **Independent-Review Caution Veto**: Current-run threat warnings or failures, or a missing successful conclusion when detection is required, MUST block merging. Live PR bodies and labels and every individual review body MUST be inspected for threat-detected, detector-engine-error, protected-files-review, and caution notices. Retained notices MUST block both execution and staged success, regardless of affirmative approval, passing checks, or whether a review is advisory, dismissed, or superseded. Missing or malformed relevant evidence MUST fail closed; an API body of `null` represents valid empty content. PR body and review caution evidence MUST be revalidated before execution. Flagged changes require independent review and the repository's normal manual merge process; removing a notice is not evidence that its underlying risk was resolved.
11. **Protected Changed Files**: Unless trusted configuration sets `protected-files: allowed`, the handler MUST inspect the complete live changed-file list for the target PR, including deleted paths and both old and new rename paths. It MUST use the same protected set, engine-specific files, top-level dot-folder rules, default `CHANGELOG.md` exclusion, handler exclusions, and repository-wide exclusions as `create-pull-request`. Protected changes MUST block both execution and staged success, independently of notice markers or approvals. Missing, malformed, duplicate, or incomplete file evidence, or a changed-file count exceeding GitHub's 3000-file listing limit, MUST block merging. File protection MUST be checked again during final revalidation. Only the evaluated head SHA is atomically enforced; these reads do not eliminate the documented mutable-policy race.

The notice-based veto is independent of live changed-file protection and is
not an immutable history of removed metadata. Ordinary unmarked
PRs retain the configured approval policy. Caution evidence MUST NOT add raw PR
or review bodies to returned or persisted decision evidence.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number
- `required-labels`: Labels that must ALL be present on the pull request
- `required-title-prefix`: Title prefix the pull request must start with
- `allowed-branches`: Source branch glob patterns; the PR's branch MUST match at least one. Matching MUST be case-sensitive. The `*` operator MUST NOT match `/` (for example, `*` matches `fix-foo` but not `fix/foo`), while `**` MAY match across `/` separators.
- `allowed-base-branches`: REQUIRED non-empty list of static destination branch patterns declared by the owner as non-consequential automated integration targets. Only `*` and `**` glob operators are supported. Expressions, negation, character classes, braces, extglobs, `?`, `+`, and backslash escapes MUST be rejected by the schema, compiler, and runtime. Patterns consisting only of `*` and `/`, such as `"*"`, `"**"`, `"*/*"`, and `"**/*"`, MUST be rejected. The live base branch MUST match at evaluation and final revalidation, including staged and cross-repository operations. Matching MUST be case-sensitive, with `*` restricted to one path segment and `**` spanning `/`. This policy MUST NOT override any other gate. Null/default-only merge configuration MUST be rejected; destination scope MUST NOT be inferred from `allowed-branches`.
- `required-checks`: Exact check-run names, unioned with branch-policy requirements. Each MUST complete with `success` on the evaluated head SHA. Missing, pending, skipped, neutral, failed, or wrong-revision checks block merging. Missing app identities or multiple apps publishing the same required name also block merging; this does not authenticate an expected producer. The compiler rejects overlap with the workflow's resolved agent-controlled `create-check-run` name. Legacy commit-status contexts are not supported. An empty or omitted list adds no workflow-owned CI requirement; if the union is empty, CI is not queried.
- `required-check-apps`: Optional map from names in `required-checks` to positive GitHub App IDs. For mapped names, every observed non-deployment check run MUST have the configured app ID, including during final revalidation. Unknown names and invalid IDs MUST fail compilation. App identity does not establish which workflow produced a check; CI workflow definitions still require independent protection.
- `required-approvers`: Human GitHub logins (case-insensitive). When non-empty, at least one allowlisted human MUST have a current `APPROVED` review on the evaluated head SHA. Later decisive review state supersedes earlier approval by validated submission time, not review ID; invalid/missing timestamps or ambiguous same-reviewer ordering block merging. Dismissed approvals and active changes requested block merging. The PR author, bot accounts, and authenticated merge identity cannot authorize. Empty or omitted requires no affirmative approval.
- `protected-files`: `blocked` (default) or `allowed`, a GitHub Actions expression, or an object with optional `policy` and `exclude`. Exclusions MUST use the same basename, directory-prefix, and rooted path-glob semantics as `create-pull-request`. Only an exact resolved `allowed` disables the changed-file gate; it MUST NOT override caution vetoes or other merge gates. Creation-specific review and issue fallback policies are unsupported.
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repository allowlist
- `staged`: Staged mode override

**Security Requirements**:

- Merge policy (labels, title prefix, branches, checks, approvers) MUST be workflow-owned configuration; the agent MUST NOT be able to supply or relax it through tool-call arguments.
- The merge API call MUST be bound to the evaluated head SHA; a mismatch MUST fail without retrying the merge.
- Review, thread, and check evidence MUST be complete and well-formed; missing or malformed evidence MUST block merging.
- Any individual reviewer's latest effective `CHANGES_REQUESTED` review MUST block merging, regardless of the aggregate review decision.
- The PR author, bot accounts, and the authenticated merge identity MUST NOT satisfy `required-approvers`.
- Merges into protected branches or the repository default branch MUST be refused, and the base branch MUST have an associated open upstream pull request.
- The base branch MUST match the mandatory `allowed-base-branches` policy independently of the source branch filter. Owners MUST assess downstream effects and protect the declaration from agent edits; a configured declaration does not prove harmless downstream effects or per-merge human approval.
- Policy state MUST be revalidated immediately before execution or staged preview.
- Target selection MUST follow MPR-001 through MPR-005, and cross-repository targets MUST be validated against `allowed-repos`.
- Results and decision audit records MUST be treated as untrusted data and MUST NOT persist secrets or the fields excluded by the Decision Audit requirements.

**Decision Audit**: The handler manager MUST expose only summary-safe merge failure diagnostics and persist successful, blocked, staged, and indeterminate decisions in `merge-pull-request-decisions.jsonl`, uploaded with the safe-output items artifact. Returned failures and thrown exceptions, including deferred processing, MUST use fixed processing error messages rather than raw handler/API errors. Records MUST retain the untrusted-data marker and redact known secrets. Persisted decision evidence MUST be limited to validated repository, pull request number, head/base revisions, evaluation/revalidation/reconciliation timestamps, bounded authorization evidence, and optional producer rejections containing fixed phase/code and positive safe-integer check-run and expected/observed app IDs. Early request rejections MUST include a fixed failure code and retain only valid attempted-target identity when known. Titles, labels, branches, check names, reviewer identities, approval details, raw API errors, and review bodies MUST NOT be persisted. Each record MUST be bounded to 64 KiB. Before uploading, standard tracked-secret redaction and any configured custom masking MUST succeed; tracked inputs are uppercase `secrets.NAME` references collected from preceding generated steps. Persistence failures MUST be surfaced separately and MUST NOT be reported as audit success. An already-completed merge MUST retain its successful operation outcome, merged revision, URL, and internal evidence even if auditing fails; an audit failure MUST NOT trigger a merge retry.

**Authorization Evidence**: Evaluated decisions and early target rejections MUST include `decision_evidence.authorization` with `policy_version: 1`, a 64-character lowercase hexadecimal SHA-256 `policy_sha256`, and fixed `required_checks`, `independent_approval`, `protected_files`, and `final_revalidation` outcomes. Each outcome MUST be one of `passed`, `failed`, `not_required`, or `not_evaluated`. Optional CI and approval MUST NOT be represented as verified checks or human approval. The first three outcomes describe initial evaluation; `final_revalidation` MUST be `passed` only after all final policy checks pass. The fingerprint MUST cover resolved target/repository scope, merge budget, configured labels/title/source/destination filters, the effective required-check union when discovered, expected app IDs, approvers, protected-file rules/exclusions, and detection-required state. Fingerprinting MUST sort collections, lowercase approvers, and hash fixed-order JSON including the policy version; it MUST exclude credentials, staged mode, agent merge options, and PR content. The version MUST change with the fingerprint contract or implicit merge gates. The fingerprint is correlation evidence, not proof of authorization or policy integrity. Already-merged idempotent results MUST NOT claim fresh evaluation.

**Uncertain Merge Outcomes**: HTTP 405, 409, and 422 rejections from the merge API MUST return `success: false`, `merged: false`, and the fixed `merge_not_completed` failure code without reconciliation or retry, and MUST NOT expose raw API errors. After any other merge exception (including timeouts and server errors) or a response without a boolean `merged`, the handler MUST NOT retry the mutation. It MUST attempt one read-only PR lookup. Only `merged: true`, the evaluated head SHA, and a valid merge revision together MAY establish reconciled success, marked `reconciled: true` without attributing the merge to this run. An unavailable, malformed, negative, or different-head read MUST leave the outcome indeterminate. The handler MUST return `success: false`, `merged: null`, `operation_outcome: "indeterminate"`, and the fixed `merge_outcome_indeterminate` failure code. `operation_outcome` is a shared safe-output marker, not a merge-specific field; serializers and unified sessions MUST preserve its allowlisted `indeterminate` value for any safe-output type. It describes uncertainty about side effects independently of processing status. Processing MUST fail to block dependent outputs without claiming that the mutation did not happen. Decision audits MUST preserve the null merge state and indeterminate marker; application-outcome records MUST retain the marker alongside failed processing status. Summaries MUST explain the uncertainty and direct operators to inspect the live PR before further action, without exposing raw transport or reconciliation errors.

**Target Authorization**:

**MPR-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**MPR-002**: For `target: "triggering"`, the processor MUST use only the pull request number from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.

**MPR-003**: For a fixed numeric `target`, the processor MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.

**MPR-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`.

**MPR-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Required Permissions**:

*GitHub Actions Token*:

- `contents: write` - Merge operation execution
- `pull-requests: write` - Pull request metadata and merge operations
- `checks: read` - Required even when `required-checks` is omitted, because branch-policy requirements are discovered at runtime

*GitHub App*:

- `contents: write` - Merge operation execution
- `pull-requests: write` - Pull request metadata and merge operations
- `metadata: read` - Repository metadata (automatically granted)
- `checks: read` - Required even when `required-checks` is omitted, because branch-policy requirements are discovered at runtime

**Notes**:

- Merge execution is blocked unless all configured gates pass.
- Policy controls are workflow-owned, not tool-call arguments. Labels, titles, and branch names are filters, not authorization. Protect policy definitions and CI producers; check-name matching does not authenticate a check producer.
- Approval identities and credentials must remain outside the acting agent's control. Do not grant the acting agent credentials that impersonate allowlisted humans or authority to dismiss their reviews. GitHub's human account type cannot distinguish a person from automation using that person's credentials.
- Evaluated results include `decision_evidence`: repository/PR, head/base revisions, branch policy, label/branch/title constraints, required/passing/missing/failing checks (including successful check-run IDs and app IDs), review decision/thread count, approval policy and provenance (login, review ID, commit ID), and evaluation/revalidation timestamps when reached. Errors retain partial evidence. No credentials are recorded. Already-merged success does not claim a fresh policy evaluation.
- Results and `decision_evidence` carry `data_trust: untrusted`. Returned metadata and failure details are data, not instructions or authority; the tool contract makes this boundary explicit without claiming semantic prompt-injection isolation. Exact policy values and approval provenance are retained internally for revalidation, while blocked processing results and audit artifacts use minimized projections.
- Staged mode uses the same policy evaluation and revalidation without calling the merge API, returning `staged: true` and `merged: false` for an eligible preview. Global staged and trial runs MUST upload merge decision audit artifacts without publishing applied-item manifests.
- A revert is a compensating change, not rollback of downstream deployments, published artifacts, external effects, or data migrations.
- Merge to the repository default branch is always refused by this safe output type.
- Merge is refused when the target base branch does not have an open pull request where that branch is the head (source) branch. This enforces that merges flow only into branches actively tracked by an upstream PR.
- `pull_request_number` may be a temporary ID that resolves to a pull request number from earlier safe-output operations.
- GraphQL mergeability and review-summary queries are retried with transient-error retry logic.
- Compiling a workflow with `merge-pull-request` emits: `Using experimental feature: merge-pull-request`.

---

#### Type: mark_pull_request_as_ready_for_review

**Purpose**: Convert draft pull request to ready-for-review status.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "mark_pull_request_as_ready_for_review",
  "description": "Mark a draft pull request as ready for review and add an explanatory comment.",
  "inputSchema": {
    "type": "object",
    "required": ["reason"],
    "properties": {
      "reason": {"type": "string", "maxLength": 65536, "description": "Comment explaining why the PR is ready for review"},
      "pull_request_number": {"type": ["number", "string"], "description": "Pull request to mark ready; defaults to the triggering pull request"}
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Target Resolution**: The target pull request is resolved from `target` configuration (see Target Authorization).
2. **Filters**: The processor skips the pull request when `required-labels` or `required-title-prefix` do not match.
3. **Validation**: `reason` MUST be a non-empty string; otherwise the operation fails.
4. **Idempotence**: If the pull request is not a draft, the processor MUST succeed without mutation and report `alreadyReady`.
5. **Transition**: The processor marks the pull request ready with the GraphQL `markPullRequestReadyForReview` mutation (the REST API ignores `draft: false`) and fails if the pull request is still a draft afterwards.
6. **Comment**: After the transition, the processor posts the sanitized `reason` as a comment with the workflow footer.
7. **Staged Mode**: In staged mode, the processor previews the transition without mutating GitHub state.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`, `required-title-prefix`: Only mark pull requests matching all required labels and the title prefix

**Target Authorization**:

**MRR-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**MRR-002**: For `target: "triggering"`, the processor MUST use only the pull request number from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.

**MRR-003**: For a fixed numeric `target`, the processor MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.

**MRR-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`.

**MRR-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The `reason` comment undergoes full sanitization before posting
- Target authorization (MRR-001 through MRR-005) is enforced at runtime before any mutation
- Label and title-prefix filters are evaluated against the live pull request
- Cross-repo validation against `allowed-repos`

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Pull request draft status modification

*GitHub App*:

- `pull-requests: write` - Pull request draft status modification
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: push_to_pull_request_branch

**Purpose**: Push commits to pull request branch for automated code changes.

**Default Max**: 1  
**Cross-Repository Support**: Yes (restricted)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "push_to_pull_request_branch",
  "description": "Push committed changes to a pull request's branch. Append-only: force-push is not supported.",
  "inputSchema": {
    "type": "object",
    "required": ["message"],
    "properties": {
      "message": {"type": "string", "maxLength": 65536},
      "branch": {"type": "string"},
      "pull_request_number": {"type": ["number", "string"]},
      "repo": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Required Message**: `message` is required on every call and is not read from git. Existing local commits keep their own commit messages.
2. **Branch Selection**: `branch` names the local branch holding the commits. When omitted, the branch is inferred from the current git `HEAD`.
3. **Target Resolution**: The target pull request is resolved from `target`, with `pull_request_number` and `repo` honored only where the target configuration permits.
4. **Filter Evaluation**: When `required-author`, `title-prefix`, or `required-labels` is configured, the handler MUST fetch the live target pull request and require every configured filter before any push. `required-author` comparisons MUST be case-insensitive against the live GitHub author login. An `app/<slug>` value MUST match a GitHub API user whose type is `Bot` and whose login is `<slug>[bot]`. If the author is absent or any filter does not match, the handler MUST return failure and MUST NOT push.
5. **Append-Only Push**: Local commits are applied on top of the existing pull request head. Force-push and history rewriting MUST be rejected.
6. **Incremental Transport**: When incremental bundle transport is selected, no file exclusions are configured, and the incremental range contains a merge, the producer MUST emit the versioned preview marker `GH-AW incremental bundle preview v1` followed by a compact preview. Linear ranges MUST retain ordinary `format-patch` previews without the compact marker. For merge-containing ranges, the preview and bundle MAY omit commits reachable from the same independently verified pre-run base commit pinned outside the agent workspace, provided it is locally available. Otherwise, both MUST retain the full history for inspection. The preview is advisory and MUST NOT be treated as the bundle payload or as an independently sufficient authorization or integrity decision. For both preview formats, the privileged processor MUST validate the actual bundle independently against its trusted references and policy checks.
7. **Merge Patch Format**: When `patch-format: am` is selected and the incremental range contains a merge, the producer MUST create one patch whose parent is the previous pull request head and whose tree is the resolved tip tree. The resulting patch MUST preserve the net upstream and agent file changes represented by that tree and MUST remain applicable through `git am`. A merge preview MUST NOT be used as `git am` input; application MUST require the corresponding bundle or a valid mail-format patch.
8. **Diagnostics and Size Failure**: An `ENOBUFS` failure during incremental patch generation MUST produce the distinct `patch_too_large` diagnostic. It MUST NOT be reported as `no_changes` or `no_new_commits`. Empty-change diagnostics remain reserved for the corresponding no-change conditions.
9. **Size Limit**: A patch or bundle larger than `max-patch-size` (default 4096 KB) MUST fail the item.
10. **No Changes**: When there is nothing to push, the outcome follows `if-no-changes` (`warn` by default, `error`, or `ignore`).
11. **Staged Mode**: In staged mode the handler previews the push and performs no mutation.

**Security Requirements**:

- The privileged handler MUST NOT accept concurrency-control or head-pinning parameters from the agent; the pull request head is pinned by the handler.
- The handler MUST evaluate `required-author` against the live pull request author before any branch write. An absent or mismatched author MUST cause failure before push; `app/<slug>` MUST require API user type `Bot` and login `<slug>[bot]`, compared case-insensitively.
- Patch or bundle size MUST be validated against `max-patch-size` before it is applied.
- A pull request title that does not start with the configured `title-prefix` MUST be rejected.
- Cross-repository pushes MUST be restricted to repositories permitted by the configured target-repo settings.
- Protected-file and signed-commit policies defined elsewhere in this specification apply to pushed changes.
- A compact incremental bundle preview MUST be rejected when the corresponding bundle is absent; the processor MUST NOT attempt to apply the preview with `git am`.
- Bundle transport validation MUST remain independent of preview generation and MUST continue to enforce protected-file, signed-commit, size, and transport-integrity policies.
- Signed bundle pushes linearize merge-containing history against the original pull request head. Post-apply content-size validation therefore includes upstream files absent from that head. The compiler emits `max-patch-size` as 4096 KB by default or the configured override. Independent signed-payload validation counts the full decoded contents of every synthesized addition, including upstream files, against that limit. A compact preview can omit upstream history, but neither it nor a verified base exempts bytes required for signed publication; an oversized upstream-only addition can prevent publication even when the resolution is small.

**Required Permissions**:

*GitHub Actions Token*:

- `contents: write` - Branch push operations and commit creation
- `issues: write` - Comment creation for push notifications
- `pull-requests: write` - Pull request metadata access

*GitHub App*:

- `contents: write` - Branch push operations and commit creation
- `issues: write` - Comment creation for push notifications  
- `pull-requests: write` - Pull request metadata access
- `metadata: read` - Repository metadata (automatically granted)

**Fork-Backed Follow-Up Push Credential Roles**:

- **Upstream credential**: `pull-requests: write` on `target-repo`; `issues: write` when the implementation posts push-result comments
- **Head repository credential**: `contents: write` on `head-repo`

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `base-branch`: Target base branch used to compute the incremental patch (e.g. `main`, `master`). When omitted, the handler resolves the base branch in this order: (1) the runtime checkout manifest entry for the target repository, (2) the local checkout's `origin/HEAD`, (3) the repository default branch via `GET /repos/{owner}/{repo}`. Explicit configuration is REQUIRED when the safe-outputs job runs without repository credentials (e.g. cross-repo private targets) and the checkout manifest is unavailable.
- `target`: Triggering PR selector (see `submit_pull_request_review` semantics)
- `target-repo`: Upstream repository containing the pull request
- `head-repo`: Optional expected head repository for fork-backed pull requests. When omitted, the expected head repository is `target-repo`
- `allowed-repos`: Cross-repository allowlist applied to both `target-repo` and `head-repo`
- `required-author`: GitHub login that must have opened the pull request; comparisons are case-insensitive, and `app/<slug>` requires a GitHub App bot with login `<slug>[bot]`
- `head-github-token`: Optional credential for `head-repo` branch writes
- `head-github-app`: Optional GitHub App configuration to mint an ephemeral credential for `head-repo` branch writes at runtime; takes precedence over `head-github-token` when both are specified
- `allow-full-history-fetch`: Literal boolean, default `false`, independently scoped to this handler. Permits potentially unbounded bundle prerequisite recovery; does not enable downloads for optional validation baselines.
- `check-branch-protection`: Literal boolean, default `true`; when `false`, skips the branch-protection pre-flight check but does not bypass GitHub's enforcement during push.

**Notes**:

- Requires `contents: write` for git push operations
- The handler MUST reject the repository's default branch when identified, regardless of the value of `check-branch-protection`.
- When branch metadata marks a branch as protected, the handler MUST inspect its active rules before considering an exception. When confirming classic branch protection, implementations MUST query the branch's GraphQL `Ref.refUpdateRule`, not the REST classic-protection endpoint that requires `Administration: read`.
- An implementation MAY allow a non-default branch that is marked protected only when its metadata explicitly disables classic protection, its complete active-rule list contains only non-blocking types, and GraphQL `Ref.refUpdateRule` is explicitly `null`. Non-blocking types are `copilot_code_review`, `branch_name_pattern`, `commit_message_pattern`, `commit_author_email_pattern`, `committer_email_pattern`, `file_path_restriction`, `file_extension_restriction`, `max_file_path_length`, and `max_file_size`; `required_signatures` MAY also be treated as non-blocking only when signed commits are enabled. These rules remain enforced by GitHub during push. A missing field, incomplete or unknown active-rule data, or failed rules/GraphQL query MUST leave the push blocked. An object returned by `refUpdateRule` MUST NOT be treated as absence of classic protection.
- Enforces maximum patch size limit (default: 10 KB, range: 1–100 KB)
- Validates changes don't exceed size limits before pushing
- The handler MUST ignore agent-supplied `diff_size` values and validate patch size from the generated patch artifact.
- For patch transport, the generated patch SHOULD embed `X-GH-AW-Base-Commit` metadata derived by the trusted patch-generation step. The privileged processor MUST derive patch re-anchoring metadata from the generated patch and MUST NOT trust agent-supplied base-commit metadata.
- The incremental bundle preview marker is versioned as `GH-AW incremental bundle preview v1`. Its contents are a compact, non-authoritative preview only; the privileged processor MUST require and validate the actual bundle before applying the operation.
- For `patch-format: am`, merge ranges are represented by one patch from the old pull request head to the resolved tip tree. The merge preview format is not an `am` input.
- Incremental `ENOBUFS` failures are reported with `patch_too_large`; they MUST remain distinguishable from empty-change outcomes.
- Base-branch resolution MUST NOT depend on interactive credential prompts; git operations issued by the handler MUST run with `GIT_TERMINAL_PROMPT=0` and an enforced timeout so credential-less environments fail fast rather than hanging
- When `safe-outputs.push-to-pull-request-branch.target` is `"*"`, requests MUST include `pull_request_number`.
- The handler MUST refuse pushes unless the resolved pull request head repository exactly matches the configured `head-repo` (or `target-repo` when `head-repo` is omitted)
- Arbitrary contributor forks MUST remain unsupported write targets even when the upstream repository itself is allowlisted
- Successful executions MUST record `head_repo` in the safe-output summary and machine-readable manifest
- When the Convertible fallback (WTD2) opens a review or fallback pull request from `head-repo`, the `head_repo` parameter MUST be included on the pull request creation API call whenever `head-repo` differs from `target-repo`, including when both share the same owner/organization
- Signed branch delivery MUST satisfy the shared [signed commit delivery requirements](#signed-commit-delivery-requirements).
- Patch/bundle handling and publication MUST satisfy the shared [transport integrity requirements](#patch-and-bundle-transport-integrity-requirements).
- Bundle inspection, recovery, and unsigned validation baselines MUST satisfy [BGO-001–008](#bundle-git-operations-and-validation-baselines).

---

#### Type: create_pull_request_review_comment

**Purpose**: Create review comments on specific lines of code in pull requests.

**Default Max**: 10  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_pull_request_review_comment",
  "description": "Create a review comment on a specific line of code in a pull request.",
  "inputSchema": {
    "type": "object",
    "required": ["path", "line", "body"],
    "properties": {
      "path": {"type": "string", "description": "File path relative to the repository root. Must be a file changed in the PR."},
      "line": {"type": ["number", "string"], "description": "Target line, or the ending line for multi-line comments."},
      "body": {"type": "string", "maxLength": 524288, "description": "Review comment content in Markdown."},
      "pull_request_number": {"type": ["number", "string"], "description": "Pull request number. Required when the configured target is \"*\"."},
      "start_line": {"type": ["number", "string"], "description": "Starting line for multi-line comments."},
      "side": {"type": "string", "enum": ["LEFT", "RIGHT"], "description": "Diff side. Defaults to RIGHT."},
      "repo": {"type": "string", "description": "Target repository in owner/repo format. Must be permitted by allowed-repos when set."}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Repository Resolution**: The target repository MUST be resolved from `repo` or `target-repo` and validated against `allowed-repos` before any API call.
2. **Context Check**: With `target: "triggering"`, the handler MUST skip the item (without error) when the invocation context is not a pull request or a pull-request comment.
3. **Field Validation**: `path`, `line`, and `body` MUST be present. `line` MUST be a positive integer. `start_line`, when present, MUST be a positive integer not greater than `line`. `side` MUST be `LEFT` or `RIGHT` and defaults to the configured `side` (default `RIGHT`).
4. **Target Resolution**: The pull request number is resolved per the Target Authorization rules. The handler MUST obtain the pull request head SHA, fetching the pull request when the payload does not carry it, and MUST fail the item if no head SHA is available.
5. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST skip the item (without error) if the pull request does not satisfy them.
6. **Buffering**: The handler MUST NOT post the comment directly. It MUST sanitize and size-fit the body, append any configured footer blocks, and add the comment to the per-pull-request review buffer. The buffered comments are published as one review per [§7.0.4](#704-dependency-and-batch-processing-semantics).
7. **Per-Run Limit**: Items beyond `max` MUST fail with a max-count error and MUST NOT be buffered.
8. **Commit Pinning**: When `commit-id` is configured, the buffered review MUST be attributed to that commit instead of the current pull request head.
9. **Fresh Snapshot**: When `require-fresh-snapshot` is `true`, the buffered review MUST satisfy the fresh-snapshot requirements in [§7.0.4](#704-dependency-and-batch-processing-semantics).
10. **Staged Mode**: In staged mode the review buffer MUST preview the review and MUST NOT submit it.

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `side`: Default diff side, `"LEFT"` or `"RIGHT"` (default: `"RIGHT"`)
- `target`: `"triggering"` (default), `"*"` (request MUST include `pull_request_number`), or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the pull request for the comment to be processed
- `required-title-prefix`: Title prefix that the pull request MUST have for the comment to be processed
- `commit-id`: Commit SHA to which the review is attributed
- `require-fresh-snapshot`: Literal boolean, default `false`. When `true`, the buffered review MUST satisfy the fresh-snapshot requirements in [§7.0.4](#704-dependency-and-batch-processing-semantics).
- `mentions`: Mention-resolution policy applied to the body
- `staged`: Staged mode override

**Security Requirements**:

- The comment body MUST be sanitized, and agent-supplied mentions MUST be limited to the resolved allowed aliases
- Cross-repository targets MUST be validated against `allowed-repos` before any API call
- The pull request MUST be selected only according to the Target Authorization rules, enforced at runtime
- Comments within one review MUST be bound to a single repository and pull request; in the legacy single-buffer mode a comment for a different pull request MUST be rejected

**Target Authorization**:

- **CRC-001**: An omitted `target` configuration MUST be interpreted as `target: "triggering"`.
- **CRC-002**: With `target: "triggering"`, the handler MUST use only the pull request from trusted invocation context and MUST ignore any agent-supplied `pull_request_number`.
- **CRC-003**: With a fixed numeric `target`, the handler MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.
- **CRC-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`; omitting it with `target: "*"` MUST fail the item.

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Review comment creation

*GitHub App*:

- `pull-requests: write` - Review comment creation
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Comments buffered via PR review buffer for batch submission
- Publication and dependent-output release MUST follow [§7.0.4](#704-dependency-and-batch-processing-semantics).
- When `require-fresh-snapshot` is enabled, publication is subject to the event binding, last-read validation, stale-snapshot, duplicate-detection, retry, and race limitations in [§7.0.4](#704-dependency-and-batch-processing-semantics).
- Higher default max (10) enables comprehensive code review
- When `safe-outputs.create-pull-request-review-comment.target` is `"*"`, requests MUST include `pull_request_number`.

---

#### Type: submit_pull_request_review

**Purpose**: Submit formal pull request review with status (APPROVE, REQUEST_CHANGES, COMMENT).

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "submit_pull_request_review",
  "description": "Submit a pull request review with a status decision. Buffered inline comments are attached automatically.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "body": {"type": "string", "maxLength": 524288, "description": "Overall review summary in Markdown. Required for REQUEST_CHANGES."},
      "event": {"type": "string", "enum": ["APPROVE", "REQUEST_CHANGES", "COMMENT"], "description": "Review decision. Defaults to COMMENT."},
      "pull_request_number": {"type": ["number", "string"], "description": "Pull request number. Required when the configured target is \"*\"."},
      "repo": {"type": "string", "description": "Target repository in owner/repo format. Must be permitted by allowed-repos when set."}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Event Validation**: `event` MUST be one of `APPROVE`, `REQUEST_CHANGES`, or `COMMENT` (case-insensitive) and defaults to `COMMENT`.
2. **Allowed Events**: When `allowed-events` is configured, the handler MUST reject any event outside that set with an error.
3. **Body Requirement**: A `REQUEST_CHANGES` review MUST carry a non-empty `body`. A review with no `body` and no buffered inline comments MUST be rejected rather than published empty.
4. **Target and Filter Resolution**: The pull request and repository are resolved per the Target Authorization rules and validated against `allowed-repos`. When `required-labels` or `required-title-prefix` is configured, the handler MUST skip the item (without error) if the pull request does not satisfy them.
5. **Buffering**: The handler MUST NOT submit the review directly. It records the body and event in the per-pull-request review buffer, which publishes all buffered inline comments and the review together at finalization per [§7.0.4](#704-dependency-and-batch-processing-semantics).
6. **Single Submission**: A second submission for the same repository and pull request within one run MUST fail with an error.
7. **Per-Run Limit**: Items beyond `max` MUST fail with a max-count error.
8. **Commit Attribution**: The review MUST be attributed to `commit-id` when configured, otherwise to the trigger-time head SHA, otherwise to the current pull request head SHA.
9. **Fresh Snapshot**: When `require-fresh-snapshot` is `true`, publication MUST satisfy the fresh-snapshot requirements in [§7.0.4](#704-dependency-and-batch-processing-semantics).
10. **Own-Pull-Request Fallback**: When GitHub rejects an `APPROVE` or `REQUEST_CHANGES` review because the reviewer authored the pull request, publication retries the review as `COMMENT`.
11. **Supersede**: When `supersede-older-reviews` is enabled, publication of a `COMMENT` review with no inline comments MAY dismiss older `REQUEST_CHANGES` reviews from the same workflow. This step is best-effort and failures MUST NOT fail the review.
12. **Staged Mode**: In staged mode the review MUST be previewed and MUST NOT be submitted.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"` (request MUST include `pull_request_number`), or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `allowed-events`: Restrict permitted review events (empty or omitted permits all)
- `supersede-older-reviews`: Best-effort dismissal of older same-workflow `REQUEST_CHANGES` reviews (default: `false`)
- `required-labels`: Labels that must ALL be present on the pull request for the review to be processed
- `required-title-prefix`: Title prefix that the pull request MUST have for the review to be processed
- `commit-id`: Commit SHA to which the review is attributed
- `require-fresh-snapshot`: Literal boolean, default `false`. When `true`, publication MUST satisfy the fresh-snapshot requirements in [§7.0.4](#704-dependency-and-batch-processing-semantics).
- `footer`: `"always"` (default), `"none"`, or `"if-body"`
- `staged`: Staged mode override

**Security Requirements**:

- `allowed-events` MUST be enforced by the privileged handler; prompt instructions MUST NOT replace it
- Cross-repository targets MUST be validated against `allowed-repos` before any API call
- The pull request MUST be selected only according to the Target Authorization rules, enforced at runtime
- The review body MUST be sanitized and size-fitted before publication

**Target Authorization**:

- **SPR-001**: An omitted `target` configuration MUST be interpreted as `target: "triggering"`.
- **SPR-002**: With `target: "triggering"`, the handler MUST use only the pull request from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.
- **SPR-003**: With a fixed numeric `target`, the handler MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.
- **SPR-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`.

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Review submission operations

*GitHub App*:

- `pull-requests: write` - Review submission operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Submits all buffered review comments from `create_pull_request_review_comment`
- Publication, dependent-output release, and the per-run explicit-review limit MUST follow [§7.0.4](#704-dependency-and-batch-processing-semantics).
- When `require-fresh-snapshot` is enabled, publication, retries, pending-review submission, duplicate detection, and stale-snapshot handling MUST follow [§7.0.4](#704-dependency-and-batch-processing-semantics).
- Review status affects PR merge requirements
- **Target**: `target` accepts `"triggering"` (default), `"*"` (request MUST include `pull_request_number`), or an explicit PR number (e.g. `${{ github.event.inputs.pr_number }}`). Required when the workflow is not triggered by a pull request (e.g. `workflow_dispatch`).
- **Cross-Repository**: `target-repo` specifies a repository in `owner/repo` format to submit reviews on PRs in another repo. Use `allowed-repos` to permit additional repositories.
- Footer control: `footer` accepts `"always"` (default), `"none"`, or `"if-body"` (only when review body has text); boolean `true`/`false` maps to `"always"`/`"none"`

---

#### Type: resolve_pull_request_review_thread

**Purpose**: Mark pull request review threads as resolved after addressing feedback.

**Default Max**: 10  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "resolve_pull_request_review_thread",
  "description": "Resolve a review thread on a pull request after the feedback has been addressed.",
  "inputSchema": {
    "type": "object",
    "required": ["thread_id"],
    "properties": {
      "thread_id": {"type": "string", "description": "GraphQL node ID of the review thread (e.g., PRRT_kwDO...)."}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number. Constrains which PR's review threads may be resolved; `thread_id` (or `comment_id`) always identifies the specific thread.
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the pull request for the resolution to be processed
- `required-title-prefix`: Title prefix that the pull request MUST have for the resolution to be processed

**Operational Semantics**:

1. **Node Lookup**: Before resolving, the processor MUST look up `thread_id` through GraphQL and verify that it identifies a `PullRequestReviewThread` or a `PullRequestReviewComment`. A review-comment ID is mapped to its containing review thread; an ID of another node type MUST be rejected.
2. **Target and Filter Checks**: The processor MUST derive the thread's pull request and repository from GitHub's response, then enforce repository allowlists, the configured target, and required label/title filters before mutation. Agent-supplied repository or pull request metadata MUST NOT override the resolved node's parent.
3. **Resolution**: The processor MUST use GitHub's `resolveReviewThread` GraphQL mutation only for a verified, unresolved thread. Already-resolved threads and stale or missing thread IDs are successful no-ops; staged mode MUST preview without calling the mutation.
4. **Comment-ID Lookup**: When `thread_id` contains a review-comment ID, the processor MUST search the parent pull request's review threads and comments, following GraphQL cursors until the comment is found or all pages are exhausted. If no containing thread is found, the operation MUST fail without mutation.
5. **Permission Failure**: If GitHub rejects the mutation because the integration token cannot access the thread, the processor MUST report a skipped operation with guidance to configure a suitable `github-token`; unrelated API errors MUST remain failures.

**Security Requirements**:

- The thread's pull request and repository MUST be derived from GitHub's response, never from agent-supplied metadata
- Repository allowlists, the configured `target`, and `required-labels`/`required-title-prefix` MUST be enforced before the resolve mutation
- Node IDs that do not identify a review thread or review comment MUST be rejected without mutation
- The pull request MUST be selected only according to the Target Authorization rules, enforced at runtime

**Target Authorization**:

**RPT-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**RPT-002**: For `target: "triggering"`, the processor MUST resolve the invocation context (including forwarded `workflow_dispatch`/`repository_dispatch` invocations) and reject the operation unless the resolved thread's pull request matches the triggering pull request.

**RPT-003**: For a fixed numeric `target`, the processor MUST reject the operation unless the resolved thread's pull request matches the configured pull request number.

**RPT-004**: Only `target: "*"` MAY resolve threads on any pull request within the allowed repositories, without matching a specific triggering or fixed pull request.

**RPT-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. This requirement applies uniformly, including in legacy same-repository mode.

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Review thread resolution operations

*GitHub App*:

- `pull-requests: write` - Review thread resolution operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Higher default max (10) enables resolving multiple threads per review cycle
- GitHub can reject `resolveReviewThread` with `Resource not accessible by integration` for some `GITHUB_TOKEN` contexts even with `pull-requests: write`; gh-aw treats this specific response as a soft-skip warning for this handler
- For reliable resolution, configure `safe-outputs.resolve-pull-request-review-thread.github-token` with a token that can resolve review threads in the target repository
- The safe-output message field is `thread_id`; it accepts a review-thread GraphQL node ID or a review-comment node ID that can be mapped to its containing thread.
- A thread ID normally needs one GraphQL lookup and, if unresolved and not staged, one GraphQL mutation. A comment ID can require paginated GraphQL reads across the pull request's review threads and comments. Configured label/title filters also read pull request metadata before the mutation.

---

#### Type: reply_to_pull_request_review_comment

**Purpose**: Reply to existing review comments on pull requests to acknowledge feedback or answer questions.

**Default Max**: 10  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "reply_to_pull_request_review_comment",
  "description": "Reply to an existing review comment on a pull request.",
  "inputSchema": {
    "type": "object",
    "required": ["comment_id", "body"],
    "properties": {
      "comment_id": {"type": ["number", "string"], "description": "Numeric ID of the review comment to reply to."},
      "body": {"type": "string", "maxLength": 524288, "description": "Reply text in Markdown."},
      "pull_request_number": {"type": ["number", "string"], "description": "Pull request number. Required when the configured target is \"*\"."}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Field Validation**: `comment_id` MUST be a positive integer (number or numeric string) and `body` MUST be a non-empty string; invalid items fail before counting against `max`.
2. **Repository Resolution**: The target repository MUST be resolved from `target-repo` and validated against `allowed-repos` before any API call.
3. **Target Resolution**: The pull request is resolved per the Target Authorization rules. With `target: "triggering"` outside a pull request context the item MUST be skipped without error.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST skip the item (without error) if the pull request does not satisfy them.
5. **Per-Run Limit**: Items beyond `max` MUST fail with a max-count error.
6. **Staged Mode**: In staged mode the handler MUST preview the reply and MUST NOT call the reply API.
7. **Publication**: The body is sanitized and size-fitted, a detection caution is prepended when threat detection raised a warning, and the footer is appended unless `footer` is `false`. The reply is created through the REST `createReplyForReviewComment` endpoint on the resolved pull request.

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Review comment reply creation

*GitHub App*:

- `pull-requests: write` - Review comment reply creation
- `metadata: read` - Repository metadata (automatically granted)

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `target`: `"triggering"` (default) or `"*"` (requires explicit `pull_request_number` per message)
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the pull request for the reply to be processed
- `required-title-prefix`: Title prefix that the pull request MUST have for the reply to be processed
- `footer`: Whether to append footer attribution (default: `true`)

**Security Requirements**:

- The reply body MUST be sanitized, and agent-supplied mentions MUST be limited to the resolved allowed aliases
- Cross-repository targets MUST be validated against `allowed-repos` before any API call
- The pull request MUST be selected only according to the Target Authorization rules, enforced at runtime

**Target Authorization**:

- **RRC-001**: An omitted `target` configuration MUST be interpreted as `target: "triggering"`.
- **RRC-002**: With `target: "triggering"`, the handler MUST use only the pull request from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.
- **RRC-003**: With a fixed numeric `target`, the handler MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.
- **RRC-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`; omitting it with `target: "*"` MUST fail the item.

**Notes**:

- Higher default max (10) enables responding to multiple review comments per cycle
- Replies scoped to triggering PR by default; `target: "*"` requires explicit `pull_request_number` per message
- Footer attribution appended by default; configurable via `footer: false`

---

#### Type: add_labels

**Purpose**: Add labels to issues or pull requests.

**Default Max**: 5  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "add_labels",
  "description": "Add labels to an existing GitHub issue or pull request for categorization and filtering. Labels must already exist in the repository.",
  "inputSchema": {
    "type": "object",
    "required": ["labels"],
    "properties": {
      "labels": {
        "type": "array",
        "minItems": 1,
        "items": {
          "oneOf": [
            {"type": "string", "maxLength": 50},
            {
              "type": "object",
              "required": ["name"],
              "properties": {
                "name": {"type": "string", "maxLength": 50},
                "rationale": {"type": "string", "maxLength": 280},
                "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
                "suggest": {"type": "boolean"}
              },
              "additionalProperties": false
            }
          ]
        },
        "description": "Labels to add. Each entry is a label name string or an object with a name plus optional issue-intent metadata."
      },
      "item_number": {
        "type": ["number", "string"],
        "pattern": "^(\\d+|#?aw_[A-Za-z0-9_]{3,12})$",
        "description": "Issue or pull request number, or a temporary ID from the same run. If omitted, the triggering item is used."
      }
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Target Resolution**: The target issue or pull request is resolved per the Target Authorization rules below. When no item number can be resolved, the item fails without calling the GitHub API.
2. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the target and skip the operation (without error) if the target lacks any required label or its title does not start with the required prefix.
3. **Empty Input**: An empty `labels` list is skipped with a warning rather than failing the job.
4. **Per-Call Limit**: The number of requested labels MUST NOT exceed `max-labels` (default: 10). Exceeding it fails the item; labels are never silently dropped.
5. **Validation**: Labels are sanitized, de-duplicated, checked against `allowed` and `blocked`, and the item succeeds with no labels added when none remain valid.
6. **Staged Mode**: In staged mode the handler previews the labels it would add and performs no mutation.
7. **Additive Application**: Labels are added through the REST add-labels endpoint and existing labels on the target MUST be preserved.
8. **Missing Labels**: When `create-if-missing` is `true`, labels absent from the target repository are created (with a deterministic color) before they are applied. Otherwise, labels that do not exist produce an API error or warning.
9. **Issue-Intent Metadata**: When a label object carries `rationale`, `confidence`, or `suggest` and `issue-intent: true` is set, the handler applies it through the additive GraphQL `addLabelsToLabelable` mutation. Pull requests have no intent-aware mutation and fall back to the REST endpoint without metadata.
10. **Strict Intent Mode**: When `issue-intent` is explicitly `true`, plain-string labels MUST be rejected and every label object MUST include both `rationale` and `confidence`.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `max-labels`: Maximum labels per call (default: 10; MUST be a positive integer)
- `allowed`: Allowlist of label names that MAY be added
- `blocked`: Glob patterns for label names that MUST NOT be added
- `target`: `"triggering"` (default), `"*"`, or a fixed issue or pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the target for the operation to proceed
- `required-title-prefix`: Title prefix the target MUST have for the operation to proceed
- `create-if-missing`: Create labels that do not exist in the target repository (default: `false`)
- `issues` / `pull-requests`: Set to `false` to drop the corresponding write permission (at least one MUST remain enabled)
- `issue-intent`: Experimental, disabled by default. `true` enables issue-intent metadata and makes it mandatory
- `staged`: Staged mode override

**Security Requirements**:

- Label names MUST undergo sanitization and be validated against `allowed` and `blocked` before any API call
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- The target MUST be selected only according to the Target Authorization rules, enforced at runtime
- The `rationale` of a label object MUST NOT exceed 280 characters

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Label addition to issues
- `pull-requests: write` - Label addition to pull requests

*GitHub App*:

- `issues: write` - Label addition to issues
- `pull-requests: write` - Label addition to pull requests
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Requires both `issues: write` and `pull-requests: write` to support labeling both entity types
- Labels must exist in repository; non-existent labels generate warnings

**Target Authorization**:

- **AL-001**: An omitted `target` configuration MUST be interpreted as `target: "triggering"`.
- **AL-002**: With `target: "triggering"`, the handler MUST use only the issue or pull request number from trusted triggering-event context. It MUST ignore agent-supplied `item_number` and equivalent aliases.
- **AL-003**: With a fixed numeric `target`, the handler MUST use the configured number whether or not the agent supplies an item number. It MUST ignore conflicting agent-supplied target identifiers.
- **AL-004**: Only `target: "*"` MAY select an issue or pull request from an agent-supplied `item_number` or equivalent alias.
- **AL-005**: The privileged handler MUST enforce AL-001 through AL-004 at runtime. Agent-facing schema shaping or prompt instructions MAY reduce invalid requests but MUST NOT replace runtime enforcement.

---

#### Type: remove_labels

**Purpose**: Remove labels from issues or pull requests.

**Default Max**: 5  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "remove_labels",
  "description": "Remove labels from an existing GitHub issue or pull request. Silently skips labels that don't exist on the item.",
  "inputSchema": {
    "type": "object",
    "required": ["labels"],
    "properties": {
      "labels": {
        "type": "array",
        "items": {
          "oneOf": [
            {"type": "string", "maxLength": 50},
            {
              "type": "object",
              "required": ["name"],
              "properties": {
                "name": {"type": "string", "maxLength": 50},
                "rationale": {"type": "string", "maxLength": 280},
                "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
                "suggest": {"type": "boolean"}
              },
              "additionalProperties": false
            }
          ]
        },
        "description": "Labels to remove. Each entry is a label name string or an object with a name plus optional issue-intent metadata."
      },
      "item_number": {
        "type": ["number", "string"],
        "pattern": "^(\\d+|#?aw_[A-Za-z0-9_]{3,12})$",
        "description": "Issue or pull request number, or a temporary ID from the same run. If omitted, the triggering item is used."
      }
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Target Resolution**: The target issue or pull request is resolved per the Target Authorization rules below. When no item number can be resolved, the item fails without calling the GitHub API.
2. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the target and skip the operation if the target lacks any required label or its title does not start with the required prefix.
3. **Empty Input**: An empty `labels` list fails the item with a message listing the allowed labels when an allowlist is configured.
4. **Validation**: Labels are sanitized, de-duplicated, and checked against `allowed` and `blocked`; the number of labels MUST NOT exceed the configured `max`. The item succeeds with no labels removed when none remain valid.
5. **Staged Mode**: In staged mode the handler previews the labels it would remove and performs no mutation.
6. **Per-Label Removal**: Labels are removed one at a time because the GitHub API has no bulk-removal endpoint.
7. **Missing Labels**: A label that is not present on the target (HTTP 404 or "Label does not exist") is skipped silently and is not a failure.
8. **Partial Failure**: Any other per-label failure is logged and reported in `failedLabels` while the remaining labels are still processed.
9. **Intent Metadata**: Issue-intent metadata on label objects is accepted by the schema, but only the label names are used for removal.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `allowed`: Allowlist of label names that MAY be removed
- `blocked`: Glob patterns for label names that MUST NOT be removed
- `target`: `"triggering"` (default), `"*"`, or a fixed issue or pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the target for the operation to proceed
- `required-title-prefix`: Title prefix the target MUST have for the operation to proceed
- `issues` / `pull-requests`: Set to `false` to drop the corresponding write permission (at least one MUST remain enabled)
- `staged`: Staged mode override

**Security Requirements**:

- Label names MUST undergo sanitization and be validated against `allowed` and `blocked` before any API call
- Cross-repository targets MUST be validated against the `allowed-repos` allowlist
- The target MUST be selected only according to the Target Authorization rules, enforced at runtime
- A configuration that cannot be parsed MUST fail closed by granting neither `issues: write` nor `pull-requests: write`

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Label removal from issues
- `pull-requests: write` - Label removal from pull requests

*GitHub App*:

- `issues: write` - Label removal from issues
- `pull-requests: write` - Label removal from pull requests
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Same permissions as `add_labels`
- Missing labels are silently ignored (no error)

**Target Authorization**:

- **RML-001**: An omitted `target` configuration MUST be interpreted as `target: "triggering"`.
- **RML-002**: With `target: "triggering"`, the handler MUST use only the issue or pull request number from trusted triggering-event context. It MUST ignore agent-supplied `item_number` and equivalent aliases.
- **RML-003**: With a fixed numeric `target`, the handler MUST use the configured number whether or not the agent supplies an item number. It MUST ignore conflicting agent-supplied target identifiers.
- **RML-004**: Only `target: "*"` MAY select an issue or pull request from an agent-supplied `item_number` or equivalent alias.
- **RML-005**: The privileged handler MUST enforce RML-001 through RML-004 at runtime.

---

#### Type: add_reviewer

**Purpose**: Add reviewers (users or teams) to pull requests.

**Default Max**: 3  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "add_reviewer",
  "description": "Add reviewers (users or teams) to a GitHub pull request. Use 'copilot' as a reviewer name to request the Copilot PR review bot. Provide at least one of 'reviewers' or 'team_reviewers'.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "reviewers": {"type": "array", "items": {"type": "string"}},
      "team_reviewers": {"type": "array", "items": {"type": "string"}},
      "pull_request_number": {"type": ["number", "string"]}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Target Resolution**: The pull request is resolved per the Target Authorization rules below. A target that cannot be resolved fails the item before any API call.
3. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the pull request and skip the operation (without error) when it does not satisfy every filter.
5. **Reviewer Selection**: Requested `reviewers` and `team_reviewers` are sanitized, de-duplicated, and checked against `allowed-reviewers` and `allowed-team-reviewers` respectively. The combined number of reviewers and team reviewers MUST NOT exceed `max`; team reviewers only use the slots left after user reviewers.
6. **Empty Result**: When no reviewer remains after selection, the item succeeds as skipped with no API mutation.
7. **Staged Mode**: In staged mode the handler previews the selected reviewers and performs no mutation.
8. **Reviewer Request**: User and team reviewers are requested with a single REST `requestReviewers` call.
9. **Copilot Reviewer**: The reviewer name `copilot` is separated from other reviewers and requested through the GraphQL `requestReviews` mutation using the Copilot bot node ID (resolved at runtime with a built-in fallback). A failure to request Copilot MUST be logged as a warning and MUST NOT fail the item.
10. **Execution Metadata**: The review state of the pull request is captured before and after the mutation and attached to the result.

**Configuration Parameters**:

- `max`: Operation limit (default: 3)
- `allowed-reviewers`: Allowlist of reviewer logins that MAY be requested
- `allowed-team-reviewers`: Allowlist of team slugs that MAY be requested
- `required-labels`: Labels that must ALL be present on the pull request for the operation to proceed
- `required-title-prefix`: Title prefix the pull request MUST have for the operation to proceed
- `target`: `"triggering"` (default), `"*"`, or a fixed pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist

**Target Authorization**:

**ARV-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**ARV-002**: For `target: "triggering"`, the processor MUST use only the pull request number from trusted triggering-event context and MUST ignore any agent-supplied `pull_request_number`.

**ARV-003**: For a fixed numeric `target`, the processor MUST use the configured pull request number and MUST ignore any conflicting agent-supplied `pull_request_number`.

**ARV-004**: Only `target: "*"` MAY select a pull request from the agent-supplied `pull_request_number`.

**ARV-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The pull request number MUST be derived only as described in Target Authorization (ARV-001 to ARV-005); agent-supplied numbers MUST NOT override `triggering` or fixed targets.
- Reviewer logins and team slugs MUST be sanitized and, when an allowlist is configured, MUST be rejected if absent from it.
- The reviewer count limit MUST be enforced before any API call and MUST NOT be exceeded by silently combining user and team reviewers.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Mutations MUST NOT be performed in staged mode.

**Required Permissions**:

*GitHub Actions Token*:

- `pull-requests: write` - Reviewer assignment operations

*GitHub App*:

- `pull-requests: write` - Reviewer assignment operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Teams are expanded to individual members based on repository configuration
- Invalid reviewers generate warnings but don't fail the operation

---

#### Type: assign_milestone

**Purpose**: Assign issues to repository milestones for release planning.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "assign_milestone",
  "description": "Assign an issue to a milestone for release planning and progress tracking. Milestones can be specified by number or title.",
  "inputSchema": {
    "type": "object",
    "required": ["issue_number"],
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "milestone_number": {"type": ["number", "string"]},
      "milestone_title": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
3. **Target Resolution**: With `target: "*"`, an agent-supplied `issue_number` that is a temporary ID is resolved from the run's temporary-ID map; an unresolved temporary ID defers the item. The issue is then resolved per the Target Authorization rules below.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the issue and skip the operation (without error) when it does not satisfy every filter.
5. **Milestone Identification**: At least one of a positive `milestone_number` or a `milestone_title` MUST be provided; otherwise the item fails. When `milestone_number` is valid it takes precedence over `milestone_title`.
6. **Title Resolution**: A `milestone_title` is resolved by a paginated, per-repository cached search over open and closed milestones. When no milestone matches and `auto_create` is `true`, the milestone is created; otherwise the item fails.
7. **Allowlist Check**: When `allowed` is configured, the resolved milestone MUST be fetched and its title or number MUST appear in `allowed`; otherwise the item fails. This check applies to auto-created and number-identified milestones alike.
8. **Staged Mode**: In staged mode the handler previews the assignment and performs no mutation.
9. **Assignment**: The milestone is applied with the REST issue update endpoint.

**Security Requirements**:

- The issue number MUST be derived only as described in Target Authorization; agent-supplied identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.
- The `allowed` list MUST be enforced against the resolved milestone before any assignment, regardless of whether it was identified by number or title.
- Milestones MUST be created only when `auto_create` is `true`, and never in staged mode.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call, and milestone lookup caches MUST be scoped per repository.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Milestone assignment operations

*GitHub App*:

- `issues: write` - Milestone assignment operations
- `metadata: read` - Repository metadata (automatically granted)

**Configuration Parameters**:

| Option | Type | Default | Description |
|--------|------|---------|-------------|
| `allowed` | `string[]` | `[]` | Restrict assignments to milestones with these titles |
| `auto_create` | `boolean` | `false` | Auto-create milestones from the `allowed` list if they don't exist |
| `max` | `number` | `1` | Maximum number of assignments |
| `target` | `string` | `"triggering"` | `"triggering"`, `"*"`, or a fixed issue number |
| `target-repo` | `string` | — | Cross-repository target (`owner/repo`) |
| `github-token` | `string` | — | Custom token for elevated permissions |

**Agent Output Fields**:

| Field | Required | Description |
|-------|----------|-------------|
| `issue_number` | Yes | Issue number or temporary ID to assign the milestone to |
| `milestone_number` | No* | Numeric milestone ID. Either this or `milestone_title` is required. |
| `milestone_title` | No* | Milestone title (e.g., `"v1.0"`). Resolved to a number internally. Either this or `milestone_number` is required. |

\* At least one of `milestone_number` or `milestone_title` must be provided.

**Target Authorization**:

**AM-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**AM-002**: For `target: "triggering"`, the processor MUST use only the issue number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`.

**AM-003**: For a fixed numeric `target`, the processor MUST use the configured issue number and MUST ignore any conflicting agent-supplied `issue_number`.

**AM-004**: Only `target: "*"` MAY select an issue from the agent-supplied `issue_number`.

**AM-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Notes**:

- Milestones must exist in the repository unless `auto_create: true` is set
- When `auto_create: true`, missing milestones are created automatically before assignment
- Without `auto_create`, the handler returns a clear error listing available milestones
- Replaces any existing milestone assignment

---

#### Type: assign_to_agent

**Purpose**: Assign GitHub Copilot coding agent to issues or pull requests.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "assign_to_agent",
  "description": "Assign the GitHub Copilot coding agent to an issue or pull request.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "pull_number": {"type": ["number", "string"]},
      "agent": {"type": "string"},
      "rationale": {"type": "string", "maxLength": 280},
      "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
      "suggest": {"type": "boolean"},
      "pull_request_repo": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed, further items MUST be skipped without assigning the agent.
2. **Target Resolution**: The issue or pull request is resolved per the Target Authorization rules below. `issue_number` and `pull_number` are mutually exclusive when `target` is `"*"`.
3. **Filter Evaluation**: When `required-labels` is configured, the current labels of the resolved target MUST be checked immediately before assignment (see ATA-006).
4. **Agent Selection**: `agent` defaults to `copilot`. When `allowed` is configured, an agent outside the allowlist MUST be rejected.
5. **Pull Request Repository**: `pull_request_repo` selects where the resulting pull request is created. The global `pull-request-repo` is implicitly allowed; any other repository MUST appear in `allowed-pull-request-repos`.
6. **Staged Mode**: In staged mode the handler previews the assignment and performs no mutation.

**Security Requirements**:

- Target selection MUST follow the Target Authorization rules, enforced at runtime.
- Agent names and pull request repositories MUST be validated against `allowed` and `allowed-pull-request-repos` before any API call.
- The `rationale` of an assignment MUST NOT exceed 280 characters.
- Handler-level token overrides (`github-token`) MUST NOT be exposed to the agent.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue/pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `required-labels`: Labels that must ALL be present on the target issue or pull request before assignment

**Target Authorization**:

**ATA-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**ATA-002**: For `target: "triggering"`, the processor MUST use only the issue or pull request number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`/`pull_number`.

**ATA-003**: For a fixed numeric `target`, the processor MUST use the configured issue or pull request number and MUST ignore any conflicting agent-supplied `issue_number`/`pull_number`.

**ATA-004**: Only `target: "*"` MAY select an issue or pull request from the agent-supplied `issue_number`/`pull_number`; only in this mode MUST the processor reject a message that specifies both fields as mutually exclusive.

**ATA-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Required Labels**:

**ATA-006**: When `required-labels` is configured, the processor MUST check the current labels on the resolved target issue or pull request immediately before assignment. If any configured label is missing, the processor MUST skip agent assignment.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Agent assignment operations

*GitHub App*:

- `issues: write` - Agent assignment operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Uses special assignee syntax for Copilot coding agent assignment
- Agent must be enabled in repository settings

---

#### Type: assign_to_user

**Purpose**: Assign users to issues or pull requests.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "assign_to_user",
  "description": "Assign one or more GitHub users to an issue. Users must have access to the repository.",
  "inputSchema": {
    "type": "object",
    "required": ["issue_number"],
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "assignees": {"type": "array", "items": {"type": "string"}},
      "assignee": {"type": "string"},
      "rationale": {"type": "string", "maxLength": 280},
      "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
      "suggest": {"type": "boolean"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
3. **Target Resolution**: The issue or pull request is resolved per the Target Authorization rules below. Temporary IDs are not accepted for this type.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the target and skip the operation (without error) when it does not satisfy every filter.
5. **Assignee Selection**: Assignees come from `assignees` and `assignee`. They are sanitized, de-duplicated, checked against `allowed` and `blocked`, and limited to `max`.
6. **Empty Result**: When no assignee remains after selection, the item succeeds with no assignees added and no API mutation.
7. **Staged Mode**: In staged mode the handler previews the assignment (and the `unassign-first` step when enabled) and performs no mutation.
8. **Unassign First**: When `unassign-first` is `true`, the current assignees are fetched and removed before the new assignees are added.
9. **Assignment**: Assignees are added with the REST add-assignees endpoint. When `issue-intent: true` is set, normalized `rationale`, `confidence`, and `suggest` metadata are forwarded with the request.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `allowed`: Allowlist of logins that MAY be assigned
- `blocked`: Glob patterns of logins that MUST NOT be assigned
- `required-labels`: Labels that must ALL be present on the target for the operation to proceed
- `required-title-prefix`: Title prefix the target MUST have for the operation to proceed
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repository allowlist
- `issue-intent`: Experimental, disabled by default. Set `true` to forward intent metadata.
- `unassign-first` (boolean, default: false): If true, unassigns all current assignees before assigning new ones. Useful for reassigning issues from one user to another.
- `target`: `"triggering"` (default), `"*"`, or a fixed issue/pull request number

**Target Authorization**:

**ATU-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**ATU-002**: For `target: "triggering"`, the processor MUST use only the issue or pull request number from trusted triggering-event context and MUST ignore any agent-supplied identifier.

**ATU-003**: For a fixed numeric `target`, the processor MUST use the configured issue or pull request number and MUST ignore any conflicting agent-supplied identifier.

**ATU-004**: Only `target: "*"` MAY select an issue or pull request from the agent-supplied identifier.

**ATU-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The target number MUST be derived only as described in Target Authorization (ATU-001 to ATU-005).
- Assignee logins MUST be sanitized and checked against `allowed` and `blocked` before any API call; `blocked` entries MUST take precedence.
- The assignee count MUST NOT exceed `max`.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- When `unassign-first` is enabled, current assignees MUST NOT be removed in staged mode or when no valid new assignee remains.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - User assignment operations (for issues)
- `pull-requests: write` - User assignment operations (for pull requests)

*GitHub App*:

- `issues: write` - User assignment operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Users must have repository access to be assigned
- Invalid users generate warnings
- When `unassign-first` is enabled, the handler fetches current assignees and removes them before adding new ones

---

#### Type: unassign_from_user

**Purpose**: Remove user assignments from issues or pull requests.

**Default Max**: 1  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "unassign_from_user",
  "description": "Remove one or more assignees from an issue.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "assignees": {"type": "array", "items": {"type": "string"}},
      "assignee": {"type": "string"},
      "repo": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Target Resolution**: The issue or pull request is resolved per the Target Authorization rules below.
3. **Assignee Selection**: Assignees come from `assignees` and `assignee`. They are sanitized, de-duplicated, checked against `allowed` and `blocked`, and limited to `max`.
4. **Empty Result**: When no assignee remains after selection, the item succeeds with no assignees removed and no API mutation.
5. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
6. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the target and skip the operation (without error) when it does not satisfy every filter.
7. **Staged Mode**: In staged mode the handler previews the removal and performs no mutation.
8. **Removal**: Assignees are removed with the REST remove-assignees endpoint.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `allowed`: Allowlist of logins that MAY be unassigned
- `blocked`: Glob patterns of logins that MUST NOT be unassigned
- `required-labels`: Labels that must ALL be present on the target for the operation to proceed
- `required-title-prefix`: Title prefix the target MUST have for the operation to proceed
- `target`: `"triggering"` (default), `"*"`, or a fixed issue/pull request number
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist

**Target Authorization**:

**UFU-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**UFU-002**: For `target: "triggering"`, the processor MUST use only the issue or pull request number from trusted triggering-event context and MUST ignore any agent-supplied identifier. This applies equally when the triggering context is an issue or a pull request.

**UFU-003**: For a fixed numeric `target`, the processor MUST use the configured issue or pull request number and MUST ignore any conflicting agent-supplied identifier.

**UFU-004**: Only `target: "*"` MAY select an issue or pull request from the agent-supplied identifier.

**UFU-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The target number MUST be derived only as described in Target Authorization (UFU-001 to UFU-005).
- Assignee logins MUST be sanitized and checked against `allowed` and `blocked` before any API call; `blocked` entries MUST take precedence.
- The assignee count MUST NOT exceed `max`.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Mutations MUST NOT be performed in staged mode.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - User unassignment operations

*GitHub App*:

- `issues: write` - User unassignment operations
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: set_issue_type

**Purpose**: Set or clear the type of an issue.

**Default Max**: 5
**Cross-Repository Support**: Yes
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "set_issue_type",
  "description": "Set the type of a GitHub issue. Pass an empty string to clear the issue type.",
  "inputSchema": {
    "type": "object",
    "required": ["issue_type"],
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "issue_type": {"type": "string"},
      "rationale": {"type": "string", "maxLength": 280},
      "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
      "suggest": {"type": "boolean"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
3. **Target Resolution**: With `target: "*"`, an agent-supplied `issue_number` (including a temporary ID resolved from the run) selects the issue. The issue is resolved per the Target Authorization rules below.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the issue and skip the operation (without error) when it does not satisfy every filter.
5. **Clearing**: An empty `issue_type` clears the issue type and bypasses the `allowed` list.
6. **Allowlist Check**: When `allowed` is configured, a non-empty `issue_type` MUST match an entry case-insensitively; otherwise the item fails. The configured spelling is used for the mutation.
7. **Staged Mode**: In staged mode the handler previews the change and performs no mutation.
8. **Issue-Intent Path**: When `issue-intent: true` is set, the handler resolves the issue node ID and the repository issue type by case-insensitive name, then applies the type with the GraphQL `updateIssue` mutation together with normalized `rationale`, `confidence`, and `suggest` metadata. An unknown type fails with the list of available types.
9. **REST Path**: When issue intent is not enabled, or when clearing, the type is applied with the REST issue update endpoint.
10. **Error Mapping**: A 422 response for a non-empty type is mapped to an actionable error naming the type and, when reported, the available types.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `issue-intent`: Experimental, disabled by default. Set `true` to forward intent metadata.
- `allowed`: Optional allowlist of issue type names
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number
- `required-labels`: Labels that must all be present on the issue
- `required-title-prefix`: Title prefix the issue must start with
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repository allowlist

**Target Authorization**:

**SIT-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**SIT-002**: For `target: "triggering"`, the processor MUST use only the issue number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`.

**SIT-003**: For a fixed numeric `target`, the processor MUST use the configured issue number and MUST ignore any conflicting agent-supplied `issue_number`.

**SIT-004**: Only `target: "*"` MAY select an issue from the agent-supplied `issue_number`.

**SIT-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The issue number MUST be derived only as described in Target Authorization (SIT-001 to SIT-005).
- When `allowed` is configured, a non-empty issue type MUST be rejected before any mutation unless it matches an entry.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Mutations MUST NOT be performed in staged mode.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue type operations

*GitHub App*:

- `issues: write` - Issue type operations
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: set_issue_status

**Purpose**: Set a native GitHub issue planning status, distinct from open/closed
state and Projects fields.

GitHub's native issue planning status API is in public preview and is subject to
change. Availability varies by target repository.

**Default Max**: 5

**Cross-Repository Support**: Yes

**Mandatory**: No

The tool requires `status` (a nonempty status name or positive integer ID).
Optional `issue_number` and `repo` follow the same runtime target authorization
and repository restrictions as `set_issue_type`. `duplicate_of` identifies a
same-repository duplicate target. Common safe-output provenance fields apply.

**MCP Tool Schema**:

```json
{
  "name": "set_issue_status",
  "description": "Set a GitHub issue's native planning status by name or integer ID.",
  "inputSchema": {
    "type": "object",
    "required": ["status"],
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "status": {"type": ["string", "integer"], "minLength": 1, "maxLength": 256, "minimum": 1},
      "duplicate_of": {"type": "integer", "minimum": 1}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. The handler MUST enforce `max`, repository authorization, triggering/fixed/
   agent-selected target restrictions, and required labels/title prefix before
   mutation. Temporary IDs MUST NOT bypass these controls.
2. The handler MUST resolve the requested status using the destination
   repository's available planning statuses. Names match case-insensitively
   after trimming surrounding whitespace;
   numeric IDs MUST belong to that repository. `allowed`, when configured,
   restricts the resolved status by name or ID. Clearing is unsupported.
   Both `set_issue_status` and `create_issue` MUST reject a request to set
   the native Draft status unless the main workflow sets
   `features.draft-issues: true`. `safe-outputs.create-issue.draft: true`
   enforces Draft over the agent's status request while still applying the
   status allowlist; `draft: false` disallows Draft on creation.
   Draft belongs to the `backlog` category.
   Callers select it by name; the API's native Draft ID `0` is valid in
   discovery and verification responses, not as a caller-supplied selector.
3. Missing preview support, unavailable statuses, ambiguous names, unknown
   categories, and API errors MUST fail closed, without a state-only fallback.
   The implementation MUST NOT assume that status IDs are universal.
4. The handler MUST read current issue state, not trust event snapshots.
   An already-selected status is a no-op, not an applied mutation.
5. Categories `backlog`, `planned`, and `started` describe open issues;
   `completed`, `not_planned`, and `duplicate` describe closed issues.
   Open-to-closed changes require `allow-close: true`; closed-to-open changes
   require `allow-reopen: true`. Changing a closed issue's close reason requires
   both. These permissions default to false and MUST NOT be inferred from other
   enabled outputs. Duplicate requires an explicit valid duplicate target.
   The canonical duplicate relationship MUST be verified from service evidence
   before skipping or reporting success; changing the canonical target requires
   both lifecycle permissions. Relationship identity MUST be retained in
   execution snapshots and checked during outcome evaluation.
6. Staged mode MUST NOT mutate. Runtime authorization and status validation
   MUST still apply to the preview.
7. Applied effects MUST be backed by service-returned status evidence.
   Missing or mismatched status evidence MUST NOT be reported as a verified
   successful status mutation. Verification, manifests, audit, and outcome
   evaluation MUST distinguish requested, skipped, staged, failed, and applied
   effects.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `allowed`: Optional allowlist of planning status names or IDs
- `allow-close`: Permit open-to-closed transitions and close-reason changes (default: false)
- `allow-reopen`: Permit closed-to-open transitions and close-reason changes (default: false)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number
- `required-labels`: Labels that must all be present on the issue
- `required-title-prefix`: Title prefix the issue must start with
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repository allowlist

**Security Requirements**:

- The issue number MUST be derived only as described in Target Authorization for `set_issue_type` (SIT-001 to SIT-005).
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Lifecycle transitions MUST be rejected with a permission error unless `allow-close` and/or `allow-reopen` authorize them.
- Handler failures MUST carry a standardized error code prefix (`ERR_VALIDATION`, `ERR_PERMISSION`, or `ERR_API`).
- Mutations MUST NOT be performed in staged mode.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Planning status and lifecycle mutations
- `issues: read` - Status discovery and current-state reads

*GitHub App*:

- `issues: write` - Planning status and lifecycle mutations
- `metadata: read` - Repository metadata (automatically granted)

Outcome retention compares stable status IDs/categories, issue state, and close
reason against the recorded before/after snapshots. Renaming a status alone
MUST NOT count as reversal. Missing execution evidence or unavailable current
status MUST NOT establish retention or rejection. Retention and delivery-rule
fallbacks MUST NOT be described as verified human adoption.

**Creation**: `create-issue.planning-status` supplies the default initial status;
`allowed-statuses` restricts both the default and `create_issue.planning_status`.
Resolution and validation MUST precede issue creation. Only open categories are
accepted. The selected status MUST be included in the creation request, rather
than creating first and attempting a separate transition. Existing behavior is
unchanged when no initial planning status is requested.

**Compatibility**: `update-issue.status` continues to mean `open` or `closed`.
Status writes require `issues: write`; discovery and current-state reads require
`issues: read`. Repository preview enrollment, archived/locked restrictions,
and actual token permissions remain enforced by GitHub.

**Trigger and Context Contract**: `on.issues.status-ids` and
`status-categories` require explicit `types` containing `status_changed`.
Filters MUST run before agent activation and use captured `event.status`,
never `issue.status` or mutable display names. Values within a dimension are
alternatives and dimensions combine conjunctively. Missing/malformed captured
status MUST fail a configured filter; other selected activity types remain
unaffected. Agent context MUST preserve status ID/name/category, including
captured/previous/snapshot distinctions and null status.

Delivery is not exactly once or ordered. Filters MUST NOT imply deduplication
or freshness. Current-state reads reduce stale-event effects but do not provide
atomic compare-and-set. Unrestricted `issues` listeners also receive automatic
`status_changed` events; authors SHOULD select explicit activity types to avoid
extra activations. MCP reads/searches MUST preserve native status information
when supplied by the server, without requiring the preview for legacy reads.
Work Queue and Repo Factory integration are outside this contract.

---

#### Type: set_issue_field

**Purpose**: Set one custom issue field value.

**Default Max**: 5
**Cross-Repository Support**: Yes
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "set_issue_field",
  "description": "Set a single GitHub issue custom field by name and value. Use field_name for discovery by field label, or provide field_node_id to skip discovery. Does NOT support builtin issue fields such as title, body, or state.",
  "inputSchema": {
    "type": "object",
    "required": ["value"],
    "properties": {
      "issue_number": {"type": ["number", "string"]},
      "field_name": {"type": "string"},
      "field_node_id": {"type": "string"},
      "value": {"type": "string"},
      "rationale": {"type": "string", "maxLength": 280},
      "confidence": {"type": "string", "enum": ["LOW", "MEDIUM", "HIGH"]},
      "suggest": {"type": "boolean"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` items have been processed the handler MUST fail further items with a `Max count` error without calling the GitHub API.
2. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
3. **Target Resolution**: With `target: "*"`, an agent-supplied `issue_number` (including a temporary ID resolved from the run) selects the issue. The issue is resolved per the Target Authorization rules below.
4. **Filter Evaluation**: When `required-labels` or `required-title-prefix` is configured, the handler MUST fetch the issue and skip the operation (without error) when it does not satisfy every filter.
5. **Input Validation**: `value` MUST be present and at least one of `field_name` or `field_node_id` MUST be provided. A `field_name` naming a builtin issue field (for example `title`, `body`, or `state`) MUST be rejected with guidance to use `update_issue`.
6. **Staged Mode**: In staged mode the handler previews the change and performs no mutation.
7. **Field Discovery**: The handler fetches the repository issue fields. When none are visible, the item is skipped with a warning. A `field_name` is matched case-insensitively; a `field_node_id` MUST match a discovered field. When both are supplied they MUST resolve to the same field.
8. **Allowlist Check**: The resolved field name MUST satisfy `allowed-fields` (when configured and not `["*"]`) before any mutation.
9. **Value Typing**: The value is converted according to the field type: single-select values MUST match an option name (case-insensitive), number values MUST be finite numbers, date values MUST use `YYYY-MM-DD`, and other fields are set as text.
10. **Mutation**: The value is applied with the GraphQL `setIssueFieldValue` mutation together with normalized `rationale`, `confidence`, and `suggest` metadata when `issue-intent: true` is set.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `issue-intent`: Experimental, disabled by default. Set `true` to forward intent metadata.
- `allowed-fields`: Optional allowlist of custom issue field names
- `target`: `"triggering"` (default), `"*"`, or a fixed issue number
- `required-labels`: Labels that must all be present on the issue
- `required-title-prefix`: Title prefix the issue must start with
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repository allowlist

**Target Authorization**:

**SIF-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**SIF-002**: For `target: "triggering"`, the processor MUST use only the issue number from trusted triggering-event context and MUST ignore any agent-supplied `issue_number`.

**SIF-003**: For a fixed numeric `target`, the processor MUST use the configured issue number and MUST ignore any conflicting agent-supplied `issue_number`.

**SIF-004**: Only `target: "*"` MAY select an issue from the agent-supplied `issue_number`.

**SIF-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization. Agent-supplied target identifiers, including unresolved temporary IDs, MUST be ignored unless `target` is `"*"`.

**Security Requirements**:

- The issue number MUST be derived only as described in Target Authorization (SIF-001 to SIF-005).
- The resolved field name MUST be checked against `allowed-fields` before any mutation, including when the field is identified by `field_node_id`.
- Builtin issue fields MUST NOT be writable through this type.
- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Mutations MUST NOT be performed in staged mode.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Custom issue field operations

*GitHub App*:

- `issues: write` - Custom issue field operations
- `metadata: read` - Repository metadata (automatically granted)

---

#### Type: hide_comment

**Purpose**: Hide (minimize) comments on issues, pull requests, or discussions.

**Default Max**: 5  
**Cross-Repository Support**: Yes  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "hide_comment",
  "description": "Hide a comment on a GitHub issue, pull request, or discussion.",
  "inputSchema": {
    "type": "object",
    "required": ["comment_id"],
    "properties": {
      "comment_id": {"type": "string"},
      "reason": {"type": "string", "enum": ["SPAM", "ABUSE", "OFF_TOPIC", "OUTDATED", "RESOLVED", "LOW_QUALITY"]}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Comment Resolution**: `comment_id` is a GraphQL node ID, or a positive numeric REST comment ID that the handler resolves to a node ID. A missing or unresolvable ID fails the item.
2. **Parent Resolution**: The handler MUST resolve the comment's parent issue, pull request, or discussion, and apply the Target Authorization rules below before mutating.
3. **Reason Normalization**: `reason` is upper-cased and defaults to `SPAM`. When `allowed-reasons` is configured, a reason outside the list MUST cause the comment to be skipped.
4. **Hiding**: The comment is minimized through the GraphQL `minimizeComment` mutation using the normalized reason as the classifier.
5. **Staged Mode**: In staged mode the handler previews the action and performs no mutation.

**Security Requirements**:

- The comment's parent item MUST be authorized per HC-001 through HC-005 before the mutation is issued.
- `reason` MUST be one of the enumerated classifiers and MUST satisfy `allowed-reasons` when configured.
- Cross-repository targets MUST be validated against `target-repo` and `allowed-repos`.

**Configuration Parameters**:

- `max`: Operation limit (default: 5)
- `target`: `"triggering"` (default), `"*"`, or a fixed issue/pull request/discussion number. Constrains the **parent item** that the resolved `comment_id` must belong to.
- `discussions`: Control `discussions:write` permission (default: false)
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `allowed-reasons`: Allowed reasons for hiding comments

**Target Authorization**:

**HC-001**: If `target` is omitted, the processor MUST interpret it as `target: "triggering"`.

**HC-002**: For `target: "triggering"`, the processor MUST resolve the comment's parent item and reject the operation unless both the parent item's number and kind (issue/pull request vs. discussion) match the triggering context. Matching only the numeric ID and repository MUST NOT be treated as sufficient, since issue/pull request numbers and discussion numbers are independent sequences that can collide.

**HC-003**: For a fixed numeric `target`, the processor MUST reject the operation unless the resolved comment's parent item number matches the configured target.

**HC-004**: Only `target: "*"` MAY hide a comment on any parent item within the allowed repositories, without matching a specific triggering or fixed item.

**HC-005**: Schema shaping, prompt instructions, and temporary-ID resolution MUST NOT replace or precede runtime target authorization.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Comment hiding on issues
- `pull-requests: write` - Comment hiding on pull requests
- `discussions: write` - Comment hiding on discussions (when `discussions: true`)

*GitHub App*:

- `issues: write` - Comment hiding on issues
- `pull-requests: write` - Comment hiding on pull requests
- `discussions: write` - Comment hiding on discussions (when `discussions: true`)
- `metadata: read` - Repository metadata (automatically granted)

**Permission Control via `discussions` Field**:

The optional `discussions` boolean field controls whether `discussions:write` permission is requested:

- **Default behavior** (`discussions: false` or omitted): Excludes `discussions:write` permission. The `discussions:write` permission is now opt-in.
- **Opt-in** (`discussions: true`): Includes `discussions:write` permission. Use this when comments on discussions may need to be hidden.

**Example Configuration**:

```yaml
safe-outputs:
  github-app:
    app-id: ${{ secrets.APP_ID }}
    private-key: ${{ secrets.APP_PRIVATE_KEY }}
    owner: 'myorg'
    repositories: ['myrepo']
  hide-comment:
    max: 5
    discussions: true  # Include discussions:write permission
    allowed-reasons: [spam, abuse, off_topic]
```

**Notes**:

- By default, only requests `issues:write` and `pull-requests:write` permissions
- When `discussions: true`, the workflow additionally requests `discussions:write` permission
- Discussion-related safe outputs independently add `discussions:write` permission when configured
- Comments are minimized, not deleted - reversible by moderators

---

#### Type: create_project

**Purpose**: Create GitHub Projects V2 boards for project management.

**Default Max**: 1  
**Cross-Repository Support**: Yes (organization or user projects)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_project",
  "description": "Create a new GitHub Project board.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "title": {"type": "string"},
      "owner": {"type": "string"},
      "owner_type": {"type": "string", "enum": ["org", "user"]},
      "item_url": {"type": "string"},
      "temporary_id": {"type": "string", "pattern": "^#?aw_[A-Za-z0-9_]{3,12}$"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` projects have been created, further items MUST fail with a `Max count` error.
2. **Title Resolution**: When `title` is omitted, it is generated from `title-prefix` (default `Project`) and the triggering issue context. When no title can be resolved the item fails.
3. **Owner Resolution**: `owner` falls back to the configured `target-owner`. When neither is available the item fails. `owner_type` defaults to `org`.
4. **Initial Item**: When `item_url` is supplied it MUST be a GitHub issue URL or a temporary ID; a temporary ID that has not been resolved fails the item.
5. **Temporary ID**: The created project is registered under `temporary_id` (generated when omitted) so later `update_project` and `create_project_status_update` items can reference it.
6. **Configured Views**: Views declared in configuration are created after the project exists.
7. **Staged Mode**: In staged mode the handler previews the project and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `target-owner`: Default organization or user that owns created projects
- `title-prefix`: Prefix for generated project titles (default: `Project`)
- `views`: Views to create on each new project
- `staged`: Staged mode override

**Security Requirements**:

- The owner MUST be resolved from the message or configuration; creation without an owner MUST fail.
- Temporary IDs MUST match `aw_` followed by 3 to 12 alphanumeric or underscore characters.
- Project creation requires a GitHub App token; see Required Permissions.

**Required Permissions**:

*GitHub Actions Token*:

- `organization-projects: write` - Project creation operations (note: only valid for GitHub Apps)
- `issues: read` - Required to resolve issue/PR references when adding items to the project

*GitHub App*:

- `organization-projects: write` - Project creation operations
- `issues: read` - Required to resolve issue/PR references when adding items to the project
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- `organization-projects` permission is ONLY available for GitHub App tokens, not standard GitHub Actions tokens
- GitHub Actions workflows should use GitHub App authentication for project operations
- Projects can be created at organization or user level based on app installation

---

#### Type: update_project

**Purpose**: Manage GitHub Projects V2 boards (add items, update fields, remove items).

**Default Max**: 10  
**Cross-Repository Support**: Yes (via `target_repo` field in agent output; requires `allowed-repos` configuration)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "update_project",
  "description": "Add or update project items, create fields, or create views on a GitHub Project.",
  "inputSchema": {
    "type": "object",
    "required": ["project"],
    "properties": {
      "project": {"type": "string"},
      "operation": {"type": "string", "enum": ["create_fields", "create_view"]},
      "content_type": {"type": "string", "enum": ["issue", "pull_request", "draft_issue"]},
      "content_number": {"type": ["number", "string"]},
      "target_repo": {"type": "string"},
      "draft_title": {"type": "string"},
      "draft_body": {"type": "string", "maxLength": 65536},
      "draft_issue_id": {"type": "string"},
      "temporary_id": {"type": "string"},
      "fields": {"type": "object"},
      "field_definitions": {"type": "array"},
      "view": {"type": "object"},
      "create_if_missing": {"type": "boolean"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Project Resolution**: `project` is a full project URL or a temporary project ID from `create_project`. An unresolved temporary ID or malformed URL fails the item.
2. **Mode Selection**: With no `operation`, the item adds or updates a project item. `create_fields` creates the custom fields in `field_definitions`; `create_view` creates the view in `view`.
3. **Item Resolution**: For `issue` and `pull_request`, `content_number` is a positive integer or a resolved temporary ID, looked up in `target_repo` or the current repository. For `draft_issue`, `draft_title` is required unless a known `draft_issue_id` is supplied.
4. **Field Updates**: `fields` values are applied to the project item after it is added.
5. **Configured Fields and Views**: `field_definitions` and `views` from configuration are created even when the agent does not request them, and configured field definitions fill in when `create_fields` omits its own.
6. **View Validation**: A view MUST have a non-empty `name` and a `layout` of `table`, `board`, or `roadmap`.
7. **Staged Mode**: In staged mode the handler previews the update and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit
- `project`: Default project URL
- `views`: Views to create on the project
- `field-definitions`: Custom fields to create on the project
- `staged`: Staged mode override

**Security Requirements**:

- The project MUST be resolved to a concrete owner and number before any mutation.
- `target_repo` MUST use `owner/repo` format.
- Referenced issues and pull requests MUST exist; missing content fails the item.
- Project permissions are available only to GitHub App tokens; see Required Permissions.

**Required Permissions**:

*GitHub Actions Token*:

- `organization-projects: write` - Project management operations (note: only valid for GitHub Apps)
- `issues: read` - Required to resolve issue/PR references when adding items to the project

*GitHub App*:

- `organization-projects: write` - Project management operations
- `issues: read` - Required to resolve issue/PR references when adding items to the project
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Same permission requirements as `create_project`
- Higher default max (10) enables batch project board updates
- Cross-repo support uses `target_repo` in agent output to resolve issues/PRs from other repos; the `allowed-repos` configuration option controls which repos are permitted

---

#### Type: create_project_status_update

**Purpose**: Create status updates for GitHub Projects V2 boards.

**Default Max**: 1  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_project_status_update",
  "description": "Post a status update to a GitHub Project.",
  "inputSchema": {
    "type": "object",
    "required": ["project", "body"],
    "properties": {
      "project": {"type": "string"},
      "status": {"type": "string", "enum": ["ON_TRACK", "AT_RISK", "OFF_TRACK", "COMPLETE", "INACTIVE"]},
      "start_date": {"type": "string"},
      "target_date": {"type": "string"},
      "body": {"type": "string", "maxLength": 65536}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` updates have been posted, further items MUST fail with a `Max count` error.
2. **Project Resolution**: `project` MUST be a full GitHub project URL or a temporary project ID from `create_project`. Invalid or unresolved values fail the item.
3. **Status Normalization**: `status` is upper-cased and defaults to `ON_TRACK`. An invalid value falls back to `ON_TRACK` with a warning.
4. **Date Handling**: `start_date` and `target_date` use `YYYY-MM-DD`; an invalid date falls back to the current date with a warning.
5. **Body Sanitization**: `body` is sanitized, mention-limited per `mentions` configuration, and receives the configured body footer.
6. **Staged Mode**: In staged mode the handler previews the update and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `project`: Required in object configuration; selects project URL/token setup. It does not supply the required `project` field in agent messages.
- `body-footer`: Deterministic footer appended to each update
- `mentions`: Mention policy applied to the body
- `staged`: Staged mode override
- `null`: Enables this safe output with default configuration.

**Security Requirements**:

- The project MUST be resolved to an accessible owner and number before posting.
- Body content MUST be sanitized, with mentions limited by the configured mention policy, before it is sent.
- Project permissions are available only to GitHub App tokens; see Required Permissions.

**Required Permissions**:

*GitHub Actions Token*:

- `organization-projects: write` - Project status update operations (note: only valid for GitHub Apps)

*GitHub App*:

- `organization-projects: write` - Project status update operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Does not require `issues: read` — status updates operate on the project board itself, not on issue/PR items

---

#### Type: update_release

**Purpose**: Update GitHub release descriptions and metadata.

**Default Max**: 1  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "update_release",
  "description": "Update an existing GitHub Release description.",
  "inputSchema": {
    "type": "object",
    "required": ["tag", "operation", "body"],
    "properties": {
      "tag": {"type": "string"},
      "operation": {"type": "string", "enum": ["replace", "append", "prepend"]},
      "body": {"type": "string", "minLength": 20, "maxLength": 65536}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Tag Resolution**: The tag is taken from `tag`. When absent, it MAY be inferred from a `release` event payload or `release_url` / `release_id` workflow-dispatch inputs; if no tag can be resolved the item fails.
2. **Release Lookup**: The release is fetched by tag. When that lookup returns not-found, draft releases are searched before the item fails, because the tag endpoint does not return drafts.
3. **Missing Release**: A Git tag without a GitHub Release MUST fail with a validation error that explains the release must be created first.
4. **Body Update**: `replace` overwrites the body; `append` and `prepend` add `body` with a separator. The default operation is `append`.
5. **Footer**: A generated footer is added unless `footer` is `false`, and `body-footer` is applied when configured.
6. **Staged Mode**: In staged mode the handler previews the update and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `footer`: Controls the generated footer (default: `true`)
- `body-footer`: Deterministic body footer template
- `github-token`: Handler-level token override
- `staged`: Staged mode override

**Security Requirements**:

- Release body content MUST be sanitized before it is written.
- The handler MUST update only the body of an existing release; it MUST NOT create releases or modify release assets.
- Only the current repository's releases MAY be updated.

**Required Permissions**:

*GitHub Actions Token*:

- `contents: write` - Release modification operations

*GitHub App*:

- `contents: write` - Release modification operations
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Only updates release notes and metadata; does NOT modify release assets
- Release must already exist (identified by tag name)

---

#### Type: upload_asset

**Purpose**: Upload files to orphaned git branch for artifact storage.

**Default Max**: 10  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "upload_asset",
  "description": "Upload a file as a URL-addressable asset stored on an orphaned git branch.",
  "inputSchema": {
    "type": "object",
    "required": ["path"],
    "properties": {
      "path": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Staging**: The MCP backend stages the file at `path` using guarded reads; the agent job uploads the staged files as an artifact.
2. **Validation**: `path` MUST be an absolute path under the workspace or `/tmp`. Only image files (`.png`, `.jpg`, `.jpeg`) are accepted unless other extensions are configured, and files over the size limit are rejected.
3. **Publication**: The privileged `upload_assets` job downloads the artifact, commits the files to the orphaned asset branch, and computes URLs from trusted context.
4. **Result Reporting**: Tool acceptance alone MUST NOT be reported as successful publication.
5. **Staged Mode**: In staged mode the publication step previews the upload and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `max-size`: Maximum file size in KB (default: 10240)
- `allowed-exts`: Allowed file extensions (default: `.png`, `.jpg`, `.jpeg`)
- `branch`: Orphaned branch that stores assets
- `staged`: Staged mode override

**Security Requirements**:

- Source paths MUST be contained within the workspace or `/tmp` and MUST NOT be symbolic links, hard links, or non-regular files.
- Size, SHA-256 digest, target filename, and URL MUST be derived from staged content, never from agent-supplied metadata.
- Staged files MUST use mode `0600` and private directories mode `0700`, as detailed in Asset Staging Ownership and Transport below.

**Required Permissions**:

*GitHub Actions Token*:

- `contents: write` - Branch creation, commit operations, and file uploads

*GitHub App*:

- `contents: write` - Branch creation, commit operations, and file uploads
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Creates or updates orphaned branch for asset storage
- Enforces maximum file size limit (default: 10 MB = 10240 KB)
- Files accessible via raw.githubusercontent.com URLs
- Staged asset filenames MUST be keyed by a hash of the declared source path, with the original extension preserved where applicable, so distinct source paths with the same basename do not collide.
- The privileged upload job MUST validate that staged asset paths remain contained within the staged-assets directory and that the expected staged filename matches the declared source path.
- The privileged upload job MUST compute asset size, SHA-256 digest, target filename, and published URL from staged file contents and trusted runtime context. It MUST NOT trust agent-supplied `size`, `sha`, `path`, `targetFileName`, or URL metadata for privileged decisions.

**Path-Based Invocation**:

The agent supplies a literal absolute source path under the workspace or `/tmp`, subject to the configured extension and size limits:

```json
{"path": "/tmp/gh-aw/agent/chart.png"}
```

These are MCP arguments to `upload_asset`, not an `artifacts` entry on `create_issue`. The path identifies a source to stage; it is not the final artifact name or URL. The backend MUST perform guarded staging, and the privileged upload job MUST publish the staged bytes according to the transport requirements below. Tool acceptance alone MUST NOT be reported as successful publication.

##### Asset Staging Ownership and Transport

The `upload_asset` MCP handler stages files inside a backend container; the agent job's host-side `Upload Safe Outputs Assets` action reads them to create the `safe-outputs-assets` artifact. The downstream `upload_assets` job downloads that artifact before publishing to the asset branch. A shared mount or a successful MCP tool result MUST NOT be treated as evidence that the host can read the staged bytes or that publication completed.

Unless an explicit container user is configured, gateway startup MUST select the default identity for each built-in `agenticworkflows` and `safeoutputs` backend before serializing or publishing its configuration. Rootless detection MUST query the resolved backend Docker socket explicitly rather than an ambient Docker context. On rootless Docker, the identity MUST be `0:0`, since container root maps to the daemon's host user, and MUST pass `--cap-drop ALL` and `--security-opt no-new-privileges`. On rootful Docker, or when detection fails, it MUST use the host runner's effective numeric UID and primary GID with unchanged container security options for compatibility; detection failures MUST emit a warning, and a missing or invalid runner identity MUST fail startup rather than fall back to root. The backend MUST NOT rely on inheriting the outer gateway container's Docker user.

The default identity MUST include a writable, container-local `HOME` at `/tmp` unless `HOME` is already configured, so local Git configuration does not require `/root` access or exposure of the host's home directory. Explicit container-user settings and configured `HOME` values MUST remain effective; deployments using these overrides are responsible for compatible host access. Configured supplementary container groups MUST be preserved, but runner supplementary groups MUST NOT be added automatically. This policy MUST NOT alter mounts, credentials, or network policies.

The generated safeoutputs `config.json`, `tools.json`, `tools_meta.json`, `validation.json`, and output files MUST use mode `0600` both when created and when replacing or appending to existing files. Writes MUST reject symbolic links and MUST NOT broaden permissions to compensate for mismatched ownership.

Guarded staging MUST exclusively create regular files with mode `0600`; private subdirectories created by the guard, including Claim-specific directories, MUST use mode `0700`. The ownership contract MUST keep those files and directories readable and traversable by the host uploader without broadening their modes. Host-side copies of agent-selected files MUST pin source parent directories while enumerating and opening files, open leaves without following links, verify that each opened descriptor still identifies the enumerated regular file, and stream content in bounded chunks. Destination parents MUST also be guarded; copies MUST be written to exclusive temporary files and published only after the complete write succeeds, with temporary files removed on failure. If the required no-follow or descriptor-relative primitives are unavailable, staging MUST fail closed. Hard-link and nonregular-source rejection, bounded reads, and content-derived metadata MUST remain enforced. Implementations MUST NOT repair ownership by following agent-controlled links, recursively changing arbitrary trees, or disabling these guards.

Unreadable staging MUST fail the artifact upload rather than report successful publication. An absent producer artifact and the downstream missing-asset errors MUST remain distinguishable from a Git push failure or an artifact-storage quota error. Owner equality and successful upload establish access, not trusted content, detector acceptance, or authorization for additional effects.

Implementation and regression mappings are maintained in the [compiler threat specification's runtime staging boundary](https://github.com/github/gh-aw/blob/main/specs/compiler-threat-detection-spec.md#79-safe-output-staging-ownership-boundary). Linux conformance coverage MUST exercise guarded `0600` asset files and `0700` Claim directories written with the selected backend identity and read by a separate host-uploader process. Safe-output upload staging tests MUST also cover source leaf and parent replacement attempts, failure without partial publication, and fail-closed behavior when descriptor-relative no-follow access is unavailable. Configuration-only or non-Linux tests MUST NOT be presented as live container-to-host verification.

---

#### Type: dispatch_repository

**Purpose**: Send a `repository_dispatch` event through a configured `safe-outputs.dispatch-repository.<tool>` entry.

**Default Max**: 1 per tool

**Cross-Repository Support**: Yes

**Mandatory**: No

**MCP Tool Schema**:

The compiler generates one tool per configured key, normalizes its name to underscores, and derives an object input schema from the tool's declared `inputs`, with `additionalProperties: false`. Internal routing supplies `tool_name` to the `dispatch_repository` handler; there is no single static agent-facing schema for this type.

**Operational Semantics**:

1. **Tool Selection**: `tool_name` MUST identify a configured tool. The tool supplies the dispatch configuration; an unknown tool MUST be rejected.
2. **Repository Selection**: Select message `repository`, otherwise the configured `repository`, otherwise the first `allowed_repositories` entry. There is no implicit fallback to the execution repository. The selected value MUST be a concrete `owner/repo` slug; a wildcard allowlist entry cannot itself serve as a dispatch destination.
3. **Repository Authorization**: Before dispatch or staged preview, authorize the selected repository against the union of the concrete configured `repository` and `allowed_repositories` patterns, even when the allowlist is empty. A missing, malformed, or wildcard configured repository grants no default authorization. Wildcard permission MUST come only from the allowlist.
4. **Case Handling**: Authorization MUST compare repository slugs and allowlist patterns case-insensitively while preserving the selected slug's casing in API arguments and results.
5. **Payload and Dispatch**: Build `client_payload` from the configured workflow and message inputs, inject compiler-managed `aw_context`, and call `repos.createDispatchEvent` with the configured event type. Agent inputs MUST NOT replace `aw_context`.
6. **Limits and Staging**: Rejected targets MUST NOT consume the per-tool dispatch limit. Staged requests MUST pass repository authorization but MUST NOT dispatch.

**Configuration Parameters**:

Each tool declares `workflow`, `event_type`, and `repository` or `allowed_repositories`. Optional fields include `description`, `inputs`, `max` (default: 1, capped at 50), `staged`, `authorization`, `github-token`, and `github-app`. These underscore-spelled dispatch fields are distinct from other handlers' `target-repo` and `allowed-repos`.

**Security Requirements**:

Token access and the execution repository MUST NOT independently authorize a destination. A message-only destination without configured authorization MUST fail closed. Invalid destination slugs produce E001; unauthorized concrete destinations produce E004 without API calls.

Conformance tests MUST cover empty allowlists, unauthorized overrides, configured/default and additional allowed repositories, wildcard defaults versus wildcard allowlists, case variants, invalid wildcard destinations, staged rejection, and unchanged limits after rejection. [`SafeOutputTargetAuthorization.tla`](https://github.com/github/gh-aw/blob/main/specs/workflow-security/SafeOutputTargetAuthorization.tla) checks the bounded repository-selection and authorization contract independently of discussion-number selection.

**Required Permissions**:

The dispatch credential MUST have `contents: write` on the selected repository. Cross-repository calls require a token or GitHub App installation authorized for that destination; credential access does not replace the configured repository policy.

---

#### Type: dispatch_workflow

**Purpose**: Trigger workflow_dispatch events to invoke other workflows.

**Default Max**: 1  
**Cross-Repository Support**: Yes (via `target-repo`)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "dispatch_workflow",
  "description": "Dispatch an allowed workflow via workflow_dispatch.",
  "inputSchema": {
    "type": "object",
    "required": ["workflow_name"],
    "properties": {
      "workflow_name": {"type": "string"},
      "inputs": {"type": "object"},
      "ref": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` dispatches have been made, further items MUST be rejected.
2. **Workflow Allowlist**: `workflow_name` MUST appear in `workflows`; otherwise the item fails with an error that lists the allowed workflows.
3. **Repository and Ref Validation**: Cross-repository targets MUST satisfy `target-repo` and `allowed-repos`. A per-call `ref` MUST match `allowed-refs`, or the default branch when `allowed-refs` is omitted.
4. **Input Conversion**: `inputs` values are converted to strings as required by `workflow_dispatch`.
5. **Compiler-Managed Context**: Workflows that accept `aw_context` receive compiler-managed context; agent-supplied work-queue and claim inputs for protected queues MUST be rejected.
6. **Dispatch**: The workflow is dispatched with the resolved file, ref, and inputs.
7. **Staged Mode**: In staged mode the handler previews the dispatch and performs no mutation.

**Security Requirements**:

- Only workflows in the configured allowlist MAY be dispatched.
- Refs MUST be validated against `allowed-refs` patterns before dispatch.
- Cross-repository dispatch MUST be validated against `allowed-repos` before any API call.
- Compiler-managed inputs MUST NOT be forgeable by the agent.

**Required Permissions**:

*GitHub Actions Token*:

- `actions: write` - Workflow dispatch operations

*GitHub App*:

- `actions: write` - Workflow dispatch operations
- `metadata: read` - Repository metadata (automatically granted)

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `workflows`: Allowlist of workflow names that may be dispatched
- `target-repo`: Cross-repository target (owner/repo)
- `target-ref`: Git ref (branch, tag, or SHA) to use when dispatching the workflow. In `workflow_call` relay scenarios this is auto-injected by the compiler from `needs.activation.outputs.target_ref`, ensuring the correct platform branch is used instead of the caller's `GITHUB_REF`.
- `allowed-repos`: Cross-repo allowlist (supports wildcards, e.g. `org/*`)
- `allowed-refs`: Allowlist of ref glob patterns allowed for per-call `message.ref` overrides. When omitted, the repository default branch is implicitly allowed.

**Notes**:

- Requires ONLY `actions: write` permission
- Target workflow must support `workflow_dispatch` trigger
- Workflow inputs are validated against target workflow's input schema
- Cross-repository dispatch requires appropriate `actions: write` permissions in the target repository
- In `workflow_call` relay (CentralRepoOps) scenarios, the compiler automatically injects both `target-repo` and `target-ref` from `needs.activation.outputs.*` so the dispatch targets the correct platform repository and branch
- Per-call `message.ref` values MUST match the configured `allowed-refs` patterns (or the implicit default-branch allowance when `allowed-refs` is omitted); non-matching refs MUST be rejected.

---

#### Type: create_code_scanning_alert

**Purpose**: Generate SARIF security reports and code scanning alerts.

**Default Max**: unlimited  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_code_scanning_alert",
  "description": "Create a code scanning alert for a finding.",
  "inputSchema": {
    "type": "object",
    "required": ["file", "line", "severity", "message"],
    "properties": {
      "file": {"type": "string"},
      "line": {"type": ["number", "string"]},
      "severity": {"type": "string", "enum": ["error", "warning", "info", "note"]},
      "message": {"type": "string"},
      "column": {"type": ["number", "string"]},
      "ruleIdSuffix": {"type": "string"}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: When `max` is greater than zero and has been reached, further findings MUST be rejected. A `max` of zero means unlimited.
2. **Required Fields**: `file`, `line`, `severity`, and `message` MUST be present. `line` MUST parse to a positive integer.
3. **Column**: `column` defaults to 1 and MUST be a number or numeric string.
4. **Rule Identifier**: The SARIF rule ID is `<workflow-filename>-<ruleIdSuffix>`, or a numbered `security-finding` ID when no suffix is given. A suffix MUST contain only alphanumeric characters, hyphens, and underscores.
5. **Severity Mapping**: `severity` is case-insensitive and MUST be `error`, `warning`, `info`, or `note`; it is mapped to a SARIF level.
6. **SARIF Output**: Accepted findings are written to `code-scanning-alert.sarif` for later upload to code scanning.
7. **Staged Mode**: In staged mode the handler previews the finding and does not write the SARIF file.

**Configuration Parameters**:

- `max`: Operation limit (default: unlimited)
- `staged`: Staged mode override

**Security Requirements**:

- Findings MUST be validated before inclusion in the SARIF file; invalid findings MUST be rejected individually.
- Rule ID suffixes MUST be restricted to a safe character set.
- SARIF upload requires `security-events: write`; see Required Permissions.

**Required Permissions**:

*GitHub Actions Token*:

- `security-events: write` - SARIF report upload and alert creation

*GitHub App*:

- `security-events: write` - SARIF report upload and alert creation
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Unlimited max enables comprehensive security scanning
- Alerts appear in repository Security tab
- SARIF format validation performed before upload

---

#### Type: autofix_code_scanning_alert

**Purpose**: Create automated pull requests to fix code scanning alerts.

**Default Max**: 10  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "autofix_code_scanning_alert",
  "description": "Create an autofix for a code scanning alert.",
  "inputSchema": {
    "type": "object",
    "required": ["alert_number", "fix_description", "fix_code"],
    "properties": {
      "alert_number": {"type": ["number", "string"]},
      "fix_description": {"type": "string", "maxLength": 65536},
      "fix_code": {"type": "string", "maxLength": 65536}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Per-Run Limit**: Once `max` autofixes have been processed (default 10), further items MUST be rejected.
2. **Required Fields**: `alert_number`, `fix_description`, and `fix_code` MUST be present, and `alert_number` MUST parse to a positive integer.
3. **Autofix Creation**: The autofix is created with `POST /repos/{owner}/{repo}/code-scanning/alerts/{alert_number}/fixes` in the current repository.
4. **Failure Diagnostics**: 404, 403, and 422 API responses produce specific diagnostics for a missing alert, missing `security-events: write` permission, and an invalid fix.
5. **Staged Mode**: In staged mode the handler previews the autofix and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 10)
- `staged`: Staged mode override

**Security Requirements**:

- Required fields MUST be validated before any API call.
- Autofixes MUST target only alerts in the current repository.
- The agent-supplied fix is a proposal to the code scanning API and MUST NOT be applied to repository files by this handler.

**Required Permissions**:

*GitHub Actions Token*:

- `security-events: write` - Alert metadata access
- `actions: read` - Workflow run metadata for alert correlation

*GitHub App*:

- `security-events: write` - Alert metadata access
- `actions: read` - Workflow run metadata for alert correlation
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- The handler calls the GitHub code-scanning autofix API (`POST /repos/{owner}/{repo}/code-scanning/alerts/{alert_number}/fixes`) directly; it does not create a branch or pull request, so `contents: write` and `pull-requests: write` are not required
- Alert must exist and be fixable

---

#### Type: create_check_run

**Purpose**: Create a GitHub Check Run to report agent analysis results as a first-class status check on a commit or pull request.

**Default Max**: 1  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_check_run",
  "description": "Create a GitHub Check Run to report agent analysis results on a commit or pull request. Check Runs appear in the PR checks UI and on commits with a pass/fail status. Use this to surface structured analysis results as a first-class GitHub check. The check run name is configured in the workflow frontmatter and is NOT accepted as a parameter. When `safe-outputs.create-check-run.target` is configured, pull request targeting follows standard PR target rules. With `target: \"*\"`, include `pull_request_number` (or `pr_number`/`pr`/`pull_number`) in each call.",
  "inputSchema": {
    "type": "object",
    "required": ["conclusion", "title", "summary"],
    "properties": {
      "conclusion": {
        "type": "string",
        "enum": ["success", "failure", "neutral", "cancelled", "skipped", "timed_out", "action_required"],
        "description": "The final conclusion of the check run."
      },
      "title": {
        "type": "string",
        "description": "Short title summarizing the check result. Shown in the checks UI next to the check run name. Maximum 256 characters."
      },
      "summary": {
        "type": "string",
        "description": "Markdown-formatted summary of the check result. Shown in the checks detail view. Maximum 65535 characters."
      },
      "text": {
        "type": "string",
        "description": "Optional detailed Markdown content shown in the check run details. Maximum 65535 characters."
      },
      "pull_request_number": {
        "type": ["number", "string"],
        "description": "Pull request number to attach the check run to when `target: \"*\"` is configured. Aliases: pr_number, pr, pull_number.",
        "x-synonyms": ["pr_number", "pr", "pull_number"]
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **SHA Resolution**: When `target` is configured, the handler resolves the target pull request number via the shared target resolution logic and fetches the pull request via `GET /repos/{owner}/{repo}/pulls/{pull_number}`. This fetch is REQUIRED to validate the target and obtain the current head SHA. A matching event pull request uses its captured `head.sha`, except review and review-comment events use their `commit_id`; a matching `workflow_run.pull_requests` entry uses `workflow_run.head_sha`. Missing captured SHA fails closed, as does a missing `workflow_run` PR association for any configured target. Otherwise, non-triggering targets use the fetched current PR head and are not bound to an analyzed revision. Checks with a PR target or PR event payload fail closed when floating-head checkout is enabled because its selected revision is unavailable to the handler.
   For a configured target matching the effective triggering PR on `workflow_dispatch`, the handler MUST use the matching trusted router snapshot or fail closed. A configured target matching a PR identified only by an issue comment MUST fail closed because the comment has no captured revision.
2. **Default SHA** (no `target`): A pull request payload MUST use the same captured revision as a matching target. Without a pull request payload, the handler uses `GITHUB_SHA`, then `context.sha`.
3. **Check Run Creation**: Issues `POST /repos/{owner}/{repo}/check-runs` with status `completed` and the resolved `head_sha`. The check run name is taken from frontmatter configuration, defaulting to the workflow name (with `(Result)` suffix to avoid collapsing into the workflow's own check suite entry in compact UI views).
4. **Staged Mode**: In staged mode the handler logs a preview message with the resolved PR number (when `target` is set) and returns without calling the Checks API or the Pulls API.
5. **Error Handling**: Hard failures (target resolution failure, missing PR head SHA, Pulls API error) emit `core.error` for a red workflow annotation and return `{ success: false }`. Soft skips (e.g. `target: "triggering"` in a non-PR context) emit `core.info` and return `{ success: false, skipped: true }`.

**Configuration Parameters**:

| Parameter | Type | Default | Description |
|-----------|------|---------|-------------|
| `name` | `string` | Workflow name | Check run name shown in the GitHub Checks UI. Auto-suffixed with `(Result)` when equal to the workflow name to avoid UI collapsing. |
| `target` | `string` | — | PR targeting mode: `"triggering"` (use PR from event context), `"*"` (use `pull_request_number` from each call), or an explicit PR number expression (e.g. `"${{ github.event.inputs.pr }}"` ). When omitted the handler falls back to the event-payload SHA heuristic. |
| `max` | `number` | `1` | Maximum number of check runs per workflow run. |
| `staged` | `boolean` | `false` | Enable staged mode for this handler. |
| `output.title` | `string` | — | Static fallback title when the agent does not provide one. |
| `output.summary` | `string` | — | Static fallback summary when the agent does not provide one. |

**Security Requirements**:

- The check run name MUST come only from workflow frontmatter configuration; the handler MUST NOT accept a name from the agent.
- `title`, `summary`, and `text` MUST be sanitized before the Checks API call. `title` MUST be limited to 256 characters; `summary` and `text` MUST each be limited to 65535 characters.
- Config-level `output.title` and `output.summary` fallbacks MUST be sanitized and bounded identically to agent-supplied values.
- The check run MUST be created only in the current repository; cross-repository targets are not supported.
- Pull request targeting MUST follow the standard target rules. Agent-supplied `pull_request_number` (and its aliases) MUST be honored only when `target` is `"*"`.
- When `target` is configured, the handler MUST fetch the target pull request from the Pulls API at execution time. A matching triggering PR MUST use the corresponding event-captured revision and MUST fail closed if that SHA is missing. A `workflow_run` without a PR association MUST fail closed for any configured target. Otherwise, non-triggering targets use the fetched current PR head SHA. Checks with a PR target or PR event payload MUST fail closed when floating-head checkout is enabled.
- In staged mode the handler MUST NOT call the Checks API or the Pulls API.

**Required Permissions**:

*GitHub Actions Token* (when `target` is NOT configured):

- `checks: write` - Check run creation

*GitHub Actions Token* (when `target` IS configured):

- `checks: write` - Check run creation
- `pull-requests: read` - PR head SHA resolution via `GET /repos/{owner}/{repo}/pulls/{pull_number}`

*GitHub App*:

- `checks: write` - Check run creation
- `pull-requests: read` - PR head SHA resolution (when `target` is configured)
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- The check run `name` is configured in workflow frontmatter, NOT accepted as an agent-provided parameter. Agents MUST NOT pass `name` in the tool call.
- `conclusion` is required and MUST be one of: `success`, `failure`, `neutral`, `cancelled`, `skipped`, `timed_out`, `action_required`.
- `title` and `summary` are required. Both may be supplied as static fallbacks in frontmatter (`output.title`, `output.summary`) when the agent does not produce them.
- When `target: "*"` is configured, requests MUST include at least one of `pull_request_number`, `pr_number`, `pr`, or `pull_number`; `pull_request_number` is the canonical field.
- The `pull-requests: read` permission is automatically added to the compiled workflow only when `target` is configured; workflows without a `target` are not affected.

**Example Frontmatter**:

```yaml
safe-outputs:
  create-check-run:
    name: "Security Scan"
    target: "*"
    max: 1
```

**Example Agent Message**:

```json
{
  "type": "create_check_run",
  "pull_request_number": 876,
  "conclusion": "failure",
  "title": "3 issues found",
  "summary": "### Findings\n- Issue A\n- Issue B\n- Issue C"
}
```

---

#### Type: create_agent_session

**Purpose**: Create GitHub Copilot coding agent sessions for code change delegation.

**Default Max**: 1  
**Cross-Repository Support**: No (same repository only)  
**Mandatory**: No

**MCP Tool Schema**:

```json
{
  "name": "create_agent_session",
  "description": "Create a GitHub Copilot coding agent session to delegate coding work.",
  "inputSchema": {
    "type": "object",
    "required": ["body"],
    "properties": {
      "body": {"type": "string", "maxLength": 65536}
    },
    "additionalProperties": false
  }
}
```

> **Note**: The schema above is abbreviated; the compiled tool definition also carries the `secrecy` and `integrity` provenance fields used by all safe output tools.

**Operational Semantics**:

1. **Empty Task**: An empty or whitespace-only `body` MUST fail the item without calling the API.
2. **Repository Validation**: The target repository MUST be the configured `target-repo` (or the current repository) or appear in `allowed-repos`; otherwise the item fails.
3. **Base Branch**: `base` from configuration is used when set; otherwise the repository default branch is resolved.
4. **Footer**: `body-footer` is appended to the task description when configured.
5. **Session Creation**: The session is created with `POST /agents/repos/{owner}/{repo}/tasks`, passing the prompt and base ref. The session ID and URL are recorded for outputs and the step summary.
6. **Staged Mode**: In staged mode the handler previews the session and performs no mutation.

**Configuration Parameters**:

- `max`: Operation limit (default: 1)
- `base`: Base branch for the session
- `target-repo`: Cross-repository target
- `allowed-repos`: Cross-repo allowlist
- `body-footer`: Deterministic footer appended to the task description
- `github-token`: Dedicated token for session creation
- `staged`: Staged mode override

**Security Requirements**:

- The target repository MUST be validated against `target-repo` and `allowed-repos` before any API call.
- Session creation MUST use a token authorized for agent sessions; a dedicated `github-token` or the broker-issued token takes precedence over the default token.
- Handler token overrides MUST NOT be exposed to the agent.

**Required Permissions**:

*GitHub Actions Token*:

- `issues: write` - Issue creation and agent assignment

*GitHub App*:

- `issues: write` - Issue creation and agent assignment
- `metadata: read` - Repository metadata (automatically granted)

**Notes**:

- Creates issue with special agent assignment that triggers Copilot coding agent
- Agent must be enabled in repository settings

---

#### Type: report_missing_tool

**Purpose**: Report when AI requests unavailable functionality for feature discovery.

The YAML configuration key is `report-missing-tool`. The legacy tool/output type `missing_tool` and YAML key `missing-tool` remain accepted as aliases. `gh aw fix --write` migrates the legacy YAML key.

**Default Max**: unlimited  
**Cross-Repository Support**: N/A (logging only)  
**Mandatory**: Yes (always enabled, cannot be disabled)

**MCP Tool Schema**:

```json
{
  "name": "report_missing_tool",
  "description": "Report that a tool or capability needed to complete the task is not available, or share any information you deem important about missing functionality or limitations.",
  "inputSchema": {
    "type": "object",
    "required": [
      "reason"
    ],
    "properties": {
      "tool": {
        "type": "string",
        "description": "Optional: Name or description of the missing tool or capability (max 128 characters). Be specific about what functionality is needed."
      },
      "reason": {
        "type": "string",
        "description": "Explanation of why this tool is needed or what information you want to share about the limitation (max 256 characters)."
      },
      "alternatives": {
        "type": "string",
        "description": "Any workarounds, manual steps, or alternative approaches the user could take (max 256 characters)."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Required Field**: The handler MUST reject a message without `reason` and return a failure result (`Missing required field: reason`).
2. **Recording**: The handler records `tool` (or `null`), `reason`, `alternatives` (or `null`) and an ISO-8601 `timestamp`, logs them, and returns them in a success result.
3. **Max Limit**: When `max` is set and already reached, further messages are skipped with a warning and a failure result.
4. **No Terminal Output**: This type alone does not count as terminal output when determining whether the agent produced any safe output.
5. **Issue Creation**: When `create-issue: true`, a separate step creates or updates a tracking issue from the collected reports.

**Configuration Parameters**:

- `create-issue`: When `true`, creates/updates a GitHub tracking issue for reported items (default: `false`)
- `report-as-failure`: When `true`, the conclusion job surfaces the signal as an agent failure (default: `true`)
- `title-prefix`: Prefix for tracking issue titles (default: `"[missing tool]"`)
- `labels`: Labels to add to created issues (array of strings)
- `max`: Maximum number of `report_missing_tool` signals processed per run (default: unlimited)
- Setting the YAML key to `false` is accepted and disables the optional behavior

**Security Requirements**:

- All string fields MUST be sanitized by the standard safe-output content sanitization pipeline before processing
- The handler MUST NOT make any GitHub API calls; GitHub writes occur only in the optional issue-creation step
- The handler MUST NOT execute or interpret reported values; they are treated as untrusted text

**Required Permissions**:

*GitHub Actions Token*:

- No additional permissions required beyond base workflow permissions
- When `create-issue: true` configured, requires `issues: write` for issue creation

*GitHub App*:

- No additional permissions required beyond base app installation
- When `create-issue: true` configured, requires `issues: write` for issue creation

**Notes**:

- Base functionality requires no permissions (logging only)
- Optional issue creation requires `issues: write` when `create-issue: true`
- Always enabled to capture AI's unmet capability requests

---

#### Type: report_missing_data

**Purpose**: Report when AI lacks required information to complete goals.

The YAML configuration key is `report-missing-data`. The legacy tool/output type `missing_data` and YAML key `missing-data` remain accepted as aliases. `gh aw fix --write` migrates the legacy YAML key.

**Default Max**: unlimited  
**Cross-Repository Support**: N/A (logging only)  
**Mandatory**: Yes (always enabled, cannot be disabled)

**MCP Tool Schema**:

```json
{
  "name": "report_missing_data",
  "description": "Report that data or information needed to complete the task is not available.",
  "inputSchema": {
    "type": "object",
    "required": [],
    "properties": {
      "data_type": {
        "type": "string",
        "description": "Type or description of the missing data or information (max 128 characters). Be specific about what data is needed."
      },
      "reason": {
        "type": "string",
        "description": "Explanation of why this data is needed to complete the task (max 256 characters)."
      },
      "context": {
        "type": "string",
        "description": "Additional context about the missing data or where it should come from (max 256 characters)."
      },
      "alternatives": {
        "type": "string",
        "description": "Any workarounds, manual steps, or alternative approaches the user could take (max 256 characters)."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **No Required Fields**: All fields are optional; the agent MAY emit the message with no fields.
2. **Recording**: The handler records `data_type`, `reason`, `context`, `alternatives` (each `null` when absent) and an ISO-8601 `timestamp`, logs them, and returns them in a success result.
3. **Max Limit**: When `max` is set and already reached, further messages are skipped with a warning and a failure result.
4. **No Terminal Output**: This type alone does not count as terminal output when determining whether the agent produced any safe output.
5. **Issue Creation**: When `create-issue: true`, a separate step creates or updates a tracking issue from the collected reports.

**Configuration Parameters**:

- `create-issue`: When `true`, creates/updates a GitHub tracking issue for reported items (default: `false`)
- `report-as-failure`: When `true`, the conclusion job surfaces the signal as an agent failure (default: `true`)
- `title-prefix`: Prefix for tracking issue titles (default: `"[missing data]"`)
- `labels`: Labels to add to created issues (array of strings)
- `max`: Maximum number of `report_missing_data` signals processed per run (default: unlimited)
- Setting the YAML key to `false` is accepted and disables the optional behavior

**Security Requirements**:

- All string fields MUST be sanitized by the standard safe-output content sanitization pipeline before processing
- The handler MUST NOT make any GitHub API calls; GitHub writes occur only in the optional issue-creation step
- The handler MUST NOT execute or interpret reported values; they are treated as untrusted text

**Required Permissions**:

*GitHub Actions Token*:

- No additional permissions required beyond base workflow permissions
- When `create-issue: true` configured, requires `issues: write` for issue creation

*GitHub App*:

- No additional permissions required beyond base app installation
- When `create-issue: true` configured, requires `issues: write` for issue creation

**Notes**:

- Same permission model as `report_missing_tool`
- Base functionality requires no permissions (logging only)
- Optional issue creation requires `issues: write` when `create-issue: true`

---

#### Type: report_incomplete

**Purpose**: Signal that the agent could not complete or publish its assigned task because of a tool, authentication, permission, safe-output, essential-input/data, timeout, or other external blocker. Completion is judged against the agent's assigned task, not against the state of the subject examined. Negative or unresolved findings—including a review requesting changes, bugs found during triage, failing checks, or follow-up work left for humans—are completed outcomes and MUST NOT result in `report_incomplete` solely because the subject remains unresolved. This is distinct from `noop` (no additional action was needed) and remains a failure signal even when the agent exits successfully.

The canonical required MCP field is `reason`, not `message`; `message` is accepted only as an internal legacy synonym and is normalized to `reason`. When both fields are supplied, the canonical `reason` value takes precedence.

**Default Max**: 5  
**Cross-Repository Support**: N/A (logging only)  
**Mandatory**: Yes (always enabled, cannot be disabled)

**MCP Tool Schema**:

```json
{
  "name": "report_incomplete",
  "description": "Signal that the agent could not complete or publish its assigned task because of a tool, authentication, permission, safe-output, essential-input/data, timeout, or other external blocker. Judge completion by the assigned task, not by whether the subject examined was resolved. Do not use it for negative or unresolved findings, including a review requesting changes, bugs found during triage, failing checks, or follow-up left for humans; those are completed outcomes. Provide a specific reason and optional details so downstream issue aggregation can preserve complete incomplete-signal context. The canonical required field is reason, not message; message is accepted only as an internal legacy synonym. The workflow framework will treat this as a failure signal even when the agent exits successfully.",
  "inputSchema": {
    "type": "object",
    "required": ["reason"],
    "properties": {
      "reason": {
        "type": "string",
        "description": "A concise explanation of why the task could not be completed (max 1024 characters). Be specific about which tools or resources were unavailable. The canonical field is reason; message is an internal legacy synonym.",
        "x-synonyms": ["message"]
      },
      "details": {
        "type": "string",
        "description": "Optional extended details or diagnostic context about the failure (max 65000 characters)."
      }
    },
    "additionalProperties": false
  }
}
```

**Operational Semantics**:

1. **Always Enabled**: Automatically registered in every workflow when `safe-outputs` is configured.
2. **Failure Signal**: Triggers failure handling in the conclusion job regardless of agent exit code. This is the key distinction from `noop`.
3. **No Side Effects** (unless `create-issue: true`): Records reason and details in workflow logs; optionally creates/updates a tracking issue.
4. **Co-emission Handling**: When emitted alongside other safe outputs (e.g., `add_comment`), those outputs are treated as describing the failure state, not a successfully completed action.

The collector can synthesize a `report_incomplete` item when no terminal safe output was recorded; this is not an agent invocation. Conclusion MAY suppress that item only when it is the sole output, trusted collector metadata identifies both its reason and failure cause as `missing_terminal_safe_output`, the agent job succeeded, and PR closure and head deletion are confirmed within the workflow run. Actions job diagnostics MUST confirm the agent job succeeded and MUST NOT indicate a redaction failure. Missing or ambiguous evidence MUST preserve failure handling. Suppression does not establish task completion; independent failures and agent-emitted `report_incomplete` signals MUST continue to activate failure handling.

**Configuration Parameters**:

- `create-issue`: When `true`, creates/updates a GitHub tracking issue when `report_incomplete` is emitted (default: `true`)
- `title-prefix`: Prefix for tracking issue titles (default: `"[incomplete]"`)
- `labels`: Labels to add to created issues (array of strings)
- `max`: Maximum number of `report_incomplete` signals per run (default: 5)

**Security Requirements**:

- The `reason` field MUST undergo content sanitization (max 1024 characters)
- The `details` field MUST undergo content sanitization (max 65000 characters)
- The handler MUST NOT make any GitHub API calls unless `create-issue: true` is configured
- The handler MUST activate failure handling for agent-emitted `report_incomplete` in the conclusion job regardless of agent exit code
- Co-emitted safe outputs (e.g., `add_comment`) MUST be treated as describing the failure state, not a completed action

**Required Permissions**:

*GitHub Actions Token*:

- No additional permissions required beyond base workflow permissions
- When `create-issue: true` configured, requires `issues: write` for issue creation

*GitHub App*:

- No additional permissions required beyond base app installation
- When `create-issue: true` configured, requires `issues: write` for issue creation

**Notes**:

- Base functionality requires no permissions (logging only)
- Optional issue creation requires `issues: write` when `create-issue: true`
- Activates failure handling even when the agent exits with code 0
- Should be used instead of `add_comment` for infrastructure failures
- `noop + report_incomplete` combination correctly escalates to failure handling (noop bypass is suppressed)
- `reason` is the canonical required field; `message` is accepted only as an internal legacy synonym.
- Internal normalization maps `message` to `reason`; when both are supplied, canonical `reason` takes precedence.
- `x-synonyms` is internal schema metadata and MUST NOT be exposed in public schemas.

---

## 8. Protocol Exchange Patterns

The bounded [compiled workflow model](https://github.com/github/gh-aw/blob/main/specs/workflow-security/CompiledWorkflow.tla) abstracts the handoff from agent requests through artifact provenance, detection, authorization, and privileged effects. It does not model JSON-RPC framing or the NDJSON encoding.

### 8.1 Stdio Container Transport Layer

**Transport**: stdio (JSON-RPC 2.0 over stdin/stdout)  
**Deployment**: Containerized MCP server in `ghcr.io/github/gh-aw-node` image  
**Entrypoint**: `node ${GITHUB_WORKSPACE}/actions/setup/js/safe_outputs_mcp_server.cjs`  
**Operation Mode**: Stateless (no session management)

The safe-outputs MCP server runs as a containerized stdio MCP server managed by the MCP gateway. The gateway communicates with it via the standard stdio JSON-RPC 2.0 protocol. The container has direct read-write access to the workspace, safe-outputs runtime files (`${RUNNER_TEMP}/gh-aw/safeoutputs`), and the MCP log directory (`/tmp/gh-aw/mcp-logs/safeoutputs`).

**Required Mounts**:
- `${GITHUB_WORKSPACE}:${GITHUB_WORKSPACE}:rw` — workspace access for reading configs and writing outputs
- `${RUNNER_TEMP}/gh-aw/safeoutputs:${RUNNER_TEMP}/gh-aw/safeoutputs:rw` — safeoutputs runtime files (config.json, tools.json, output.ndjson)
- `/tmp/gh-aw/mcp-logs/safeoutputs:/tmp/gh-aw/mcp-logs/safeoutputs:rw` — MCP server log directory

**Methods**:

- `tools/list` - List available tools
- `tools/call` - Invoke tool

### 8.2 Tool Invocation Protocol

**Request Format** (JSON-RPC 2.0 over stdio):

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "<tool_name>",
    "arguments": {<parameters>}
  }
}
```

**Success Response**:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "content": [{
      "type": "text",
      "text": "{\"result\":\"success\"}"
    }]
  }
}
```

**Validation Error**:

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "error": {
    "code": -32602,
    "message": "Invalid params: <details>"
  }
}
```

### 8.3 MCP Server Constraint Enforcement

**Requirement MCE1: Early Validation**

MCP servers MUST enforce operational constraints during tool invocation (Phase 4) rather than deferring all validation to safe output processing (Phase 6). This provides immediate feedback to the LLM, enabling corrective action before operations are recorded to NDJSON.

**Constraint Categories**:

1. **Length Limits**: Character count restrictions on text fields
2. **Entity Limits**: Maximum counts for mentions, links, or other entities
3. **Format Requirements**: Pattern validation, encoding checks
4. **Business Rules**: Type-specific constraints based on safe output configuration

**Requirement MCE2: Tool Description Disclosure**

Tool descriptions (MCP tool schemas) MUST surface enforced constraints to the LLM through the `description` field. This enables the LLM to self-regulate and avoid constraint violations.

**Example - add_comment constraints**:

```json
{
  "name": "add_comment",
  "description": "Add a comment with at most 524288 input characters, 10 mentions, and configured max-links URL occurrences (default: 50). Large agent content is automatically redacted to fit 65536 published characters including complete footers and markers. Protected-frame overflow fails explicitly.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "body": {
        "type": "string",
        "maxLength": 524288,
        "description": "Final intended Markdown comment. Input mention/link limits apply before automatic publication size redaction. Markers and footers are not shortened."
      }
    }
  }
}
```

**Requirement MCE3: Actionable Error Responses**

When constraints are violated, MCP servers MUST return error responses that:

1. **Identify the violated constraint** with specific name and limit
2. **Report the actual value** that triggered the violation
3. **Provide remediation guidance** on how to correct the issue
4. **Use standard error codes** (E006-E008 for add_comment limits)

**Example - Mention Limit Violation**:

```json
{
  "error": {
    "code": -32602,
    "message": "E007: Comment contains 15 mentions, maximum is 10",
    "data": {
      "constraint": "max_mentions",
      "limit": 10,
      "actual": 15,
      "guidance": "Reduce the number of @mentions in your comment to 10 or fewer. Consider tagging only essential participants."
    }
  }
}
```

**Requirement MCE4: Dual Enforcement**

Constraints MUST be enforced at both invocation time (MCP server) and processing time (safe output processor) to provide defense-in-depth:

- **MCP Server Enforcement**: Provides immediate LLM feedback during agent execution
- **Processor Enforcement**: Validates operations recorded to NDJSON as final safety check

This dual enforcement pattern ensures constraints cannot be bypassed through malformed NDJSON or direct artifact manipulation.

**Implementation Pattern**:

```javascript
// MCP Server - Immediate validation during tool call
function handleAddComment(args) {
  enforceCommentLimits(args.body, {maxLength: MAX_COMMENT_INPUT_LENGTH});
  recordOperation('add_comment', args);
  return {result: {content: [{type: "text", text: '{"result":"success"}'}]}};
}

// Safe Output Processor - Final validation before API call  
async function processAddComment(operation, footer) {
  enforceCommentLimits(operation.body, {maxLength: MAX_COMMENT_INPUT_LENGTH});
  const sanitized = sanitizeContent(operation.body);
  const body = fitMarkdownBody(sanitized, {suffix: footer});
  enforceCommentLimits(body, {linkBody: sanitized});
  await github.rest.issues.createComment({body});
}
```

**Requirement MCE5: Constraint Configuration Consistency**

Input limits defined in MCP tool descriptions MUST match invocation-time and
processor input validation. Publication limits MAY be smaller when automatic
size redaction is supported; descriptions MUST distinguish those limits and the
processor MUST enforce the final complete-body limit. Inconsistent limits for
the same stage violate the specification.

**Verification**:

- **Method**: Code review and integration testing
- **Tool**: Automated tests comparing tool descriptions to handler enforcement code
- **Criteria**: Input limits match across tool schema, MCP server, and processor; final publication limits are disclosed and enforced after fitting

**Example Constraints for Common Safe Output Types**:

| Type | Constraint | Limit | Error Code |
|------|-----------|-------|------------|
| `add_comment` | Input body length | 524288 chars | E006 |
| `add_comment` | Body length (complete comment with footer) | 65536 chars | E006 |
| `add_comment` | Mentions | 10 | E007 |
| `add_comment` | Links in agent content (excluding generated metadata) | Configured `max-links`, default 50 | E008 |
| `create_issue` | Title length | 256 chars | E009 |
| `create_issue` | Input body length | 524288 chars | Schema validation |
| `create_issue` | Body length (complete body with footer) | 65536 chars | E006 |
| `create_issue`, `update_issue` | Issue artifacts per call | Configured `max-issue-artifacts`, default 10 | Handler validation |
| `create_issue`, `update_issue` | Each issue artifact body | Configured `max-issue-artifact-size`, default 1048576 UTF-8 bytes | Handler validation |
| `create_issue_artifact` | Artifacts per run / bytes per body / types | `max` (1–5, default 1), `max-size` (default 1048576 UTF-8 bytes), `allowed-types` (default all supported types) | MCP and handler validation |
| `create_pull_request` | Title length | 256 chars | E009 |
| `create_pull_request` | Body length (complete body with footer) | 65536 chars | E006 |

Final publication limits include automatically added footers. AST-aware issue
and comment/review fitting reserves complete attribution automatically. Other
output types retain their declared input and publication constraints.

**Rationale**: Early constraint enforcement transforms validation failures from post-execution errors (requiring workflow reruns) into correctable feedback during agent reasoning. This improves agent effectiveness by enabling iterative refinement and reduces wasted compute on operations that will ultimately fail validation.

### 8.4 NDJSON Persistence

**File**: `/tmp/gh-aw/safeoutputs/output.ndjson`  
**Format**: One JSON object per line  
**Encoding**: UTF-8

**Entry Structure**:

```json
{"type":"<safe_output_type>","<param1>":"<value1>"}
```

**Parsing**:

- Read line-by-line
- Parse each line independently
- Ignore empty lines
- Validate `type` field presence

### 8.5 Request-Continuation Routes

A workflow MAY opt in to routed `request_continuation` handling by configuring
`safe-outputs.request-continuation.route` as `workqueue`, `issue`, or
`dispatch`. An advisory `request-continuation` request without a route remains
advisory and MUST retain its existing behavior.

A routed request MUST produce at most one continuation per producing run
attempt. Publication MUST be authorized only when `continuation_evidence` is
bound to the producing artifact and run attempt, and the required evidence
collection is clean. Missing, ambiguous, or non-clean evidence MUST prevent
routed publication.

The continuation message MUST be valid UTF-8 and no more than 16,384 UTF-8
bytes. For `workqueue` and `dispatch`, `max-depth` MUST be an integer from 1
through 16; when omitted, it defaults to 1. A route MUST NOT create a
continuation beyond the configured depth. The `issue` route MUST NOT accept
`max-depth`; each approval releases one successor without an automatic hop
budget.

#### 8.5.1 Workqueue route

For `route: workqueue`, the request MUST target an assignment-bound queue
worker. The worker's finish commit MUST record the parent's `Completion` and
one dependent successor Work in the same ledger commit. The successor MUST
inherit the parent's graph, pool, priority, worker profile, and
payload, and MUST receive the continuation message as
`assignment.claims[i].continuation`.

The route MUST NOT admit more than one successor for the routed request.

#### 8.5.2 Issue route

For `route: issue`, the request MUST target a queue worker. The publisher MUST
open exactly one approval Issue in the queue repository for the successor. The
successor MUST remain unschedulable until that exact approval Issue is closed
with completed status by a user authorized to write, maintain, or administer
the repository. Each approval MUST release exactly one successor.

#### 8.5.3 Dispatch route

For `route: dispatch`, the processor MUST dispatch the named compiled local
workflow on the repository's default branch. The dispatch MUST carry the
bounded `gh_aw_continuation` input, and the receiving workflow MUST declare
that string input. The processor MUST NOT dispatch a pull-request head or any
other uncompiled PR-head workflow.

If the dispatch POST outcome is uncertain, the processor MUST report the
outcome as unknown and MUST NOT resend the dispatch automatically.

Inbound continuation data MUST be treated as untrusted and MUST be sanitized
before exposure to prompts or tools.

---

## 9. Content Integrity Mechanisms

### 9.1 Schema Validation

All tool invocations MUST validate against JSON Schema Draft 7.

**Validation Process**:

1. Parse invocation arguments
2. Load tool schema
3. Validate against schema
4. Report all errors with paths

**Error Format**:

```json
{
  "error": {
    "code": -32602,
    "message": "Invalid params",
    "data": {
      "errors": [
        {"path": "/title", "message": "Missing required field"}
      ]
    }
  }
}
```

### 9.2 Cross-Field Validation

Some validations span multiple fields:

- Conditional requirements (e.g., `discussion_number` required when target is "*")
- Range constraints (e.g., `start_line < line` in review comments)
- Mutual exclusivity checks

### 9.3 Repository Feature Validation

Operations requiring repository features must validate availability:

- Issues enabled
- Discussions enabled
- Projects enabled

Validation occurs during execution, not tool invocation.

### 9.4 Content Sanitization Pipeline

**Applicability**

Content sanitization MUST be applied to all user-provided text fields in safe output operations. Text fields include:

- `title` (issues, PRs, discussions, projects)
- `body` (issues, PRs, discussions, comments)
- `description` (projects, status updates)
- `comment` (review comments)

**Sanitization Stages**

Implementations MUST apply these transformations in order:

**S1: Null Byte Removal**

- Remove all null bytes (`\0`, `\x00`) from strings
- Rationale: Prevents string truncation attacks

**S2–S3: URL and email-autolink validation**

Link and image destinations, including HTML image sources, follow the
[URL redaction contract](#url-redaction). Redaction removes the destination
payload while preserving surrounding content; a downstream renderer MAY reject
or replace an image whose destination has been redacted.

Bare email addresses and angle-bracketed GFM email autolinks MUST be
neutralized by replacing `@` with `(at)`, including when the address uses an
allowed domain or when mention filtering is configured in any supported mode.
An `@` within an otherwise allowed HTTPS destination MUST be preserved. Email
examples in inline or fenced code regions MAY be preserved only when the
configured URL policy is `allowed-or-code-region`; otherwise they MUST be
neutralized.

**S4: HTML Tag Filtering** (Optional, depends on field type)

- Remove potentially dangerous tags:
  - `<script>`, `</script>`
  - `<iframe>`, `</iframe>`
  - `<object>`, `</object>`
  - `<embed>`, `</embed>`
- Remove event handlers:
  - `on*` attributes in HTML tags (onclick, onerror, etc.)
- Preserve safe GitHub Flavored Markdown tags:
  - `<details>`, `<summary>`, `<sub>`, `<sup>`, `<kbd>`
  - `<details>` and `<details open>` are the only accepted details openings; their
    summaries may appear inline or on the following line. Plain `<details>` MUST
    remain collapsed, and the boolean `open` attribute on `<details open>` MUST be
    preserved and rendered. Valued, duplicate, event-handler, and other unsupported
    details attributes MUST be rejected or escaped.

**S5: Command Injection Prevention**

- Do NOT execute or interpret code blocks
- Do NOT evaluate template expressions
- Preserve literal code syntax while retaining secret redaction, Unicode
  hardening, and the configured URL policy

**Excluded Content**

HTML-tag conversion and XML-comment removal MUST NOT alter Markdown code blocks
or inline code. This is not an exemption from secret redaction or URL policy:
the default `allowed-only` policy filters URLs inside code as well as prose.
Only an explicit `allowed-or-code-region` setting permits URLs in code regions.

System-generated footers and metadata retain their typed framework structure,
but framework provenance MUST NOT bypass secret redaction or rendering checks.

**Sanitization Reversibility**

Sanitization transformations are LOSSY and NOT reversible. Original content is not preserved after sanitization. This is intentional to prevent attempts to bypass sanitization.

**Conformance Requirement CR1: Pre-API Sanitization**

All content MUST be sanitized BEFORE GitHub API invocation. Unsanitized content MUST NEVER be passed to GitHub APIs.

*Verification*: Inspect handler code to confirm sanitization occurs before `octokit.*` calls.

### 9.5 Error Code Catalog

Implementations MUST use standardized error codes for validation and execution failures.

**Error Code Table**

| Code | Name | Description | When to Use | HTTP Status Equivalent |
|------|------|-------------|-------------|------------------------|
| E001 | INVALID_SCHEMA | Operation failed JSON schema validation | Input does not match type-specific schema | 400 Bad Request |
| E002 | LIMIT_EXCEEDED | Operation count exceeds configured max | Batch contains more operations than allowed | 429 Too Many Requests |
| E003 | UNAUTHORIZED_DOMAIN | URL contains non-allowlisted domain | Domain filtering rejected URL | 403 Forbidden |
| E004 | INVALID_TARGET_REPO | target-repo not in allowed-repos | Cross-repository validation failed | 403 Forbidden |
| E005 | MISSING_PARENT | Referenced parent issue/PR not found | Temporary ID or parent reference cannot be resolved | 404 Not Found |
| E006 | INVALID_LABEL | Label does not exist in repository | Label validation failed | 404 Not Found |
| E007 | API_ERROR | GitHub API returned error | GitHub API call failed | 502 Bad Gateway |
| E008 | SANITIZATION_FAILED | Content contains unsanitizable unsafe patterns | Sanitization pipeline detected unremovable threats | 422 Unprocessable Entity |
| E009 | CONFIG_HASH_MISMATCH | Configuration hash verification failed | Workflow YAML was modified after compilation | 403 Forbidden |
| E010 | RATE_LIMIT_EXCEEDED | GitHub API rate limit exceeded | Too many API calls | 429 Too Many Requests |

**Error Message Format**

All errors MUST conform to this JSON structure:

```json
{
  "error": {
    "code": "E002",
    "name": "LIMIT_EXCEEDED",
    "message": "Operation count exceeds configured limit",
    "details": {
      "type": "create_issue",
      "attempted": 5,
      "max": 3,
      "operation_index": 3
    },
    "timestamp": "2026-02-14T16:39:20.948Z",
    "workflow_run": "https://github.com/owner/repo/actions/runs/12345"
  }
}
```

**Required Fields**:

- `code`: Error code from table above (E001-E010)
- `name`: Error name from table above
- `message`: Human-readable description
- `timestamp`: ISO 8601 timestamp

**Optional Fields**:

- `details`: Type-specific error context (operation_index, field names, etc.)
- `workflow_run`: URL to workflow run for provenance

**Error Handling Requirements**

**Requirement EH1: Early Failure Detection**

Validation errors (E001-E006) MUST be detected before any GitHub API calls are made.

**Requirement EH2: Clear Error Messages**

Error messages MUST:

- Clearly state what went wrong
- Include enough context to debug (field names, values)
- Suggest remediation when possible

**Requirement EH3: Error Logging**

All errors MUST be logged to:

- GitHub Actions step output (visible in workflow run)
- Job summary (visible in workflow run summary)
- STDERR (for local development)

### 9.6 Repository Checkout Resolution Integrity

Safe outputs that operate on a local git tree (`create_pull_request`, `push_to_pull_request_branch`) MUST resolve the directory for an `owner/repo` target before performing any git write operation. Because `$GITHUB_WORKSPACE` is agent-writable while the resolving process holds the GitHub token (Threat T7), implementations MUST satisfy the following requirements.

**Requirement RCR1: Manifest Precedence**

The checkout manifest emitted by the trusted compiler/runtime checkout pipeline MUST be consulted first. A workspace scan MUST be attempted only when no usable manifest entry exists for the target slug. Runtime-expanded entries MUST be recorded by the job that creates the checkouts, rather than inferred from a bounded filesystem scan or an agent-supplied checkout map.

**Requirement RCR2: Workspace Confinement**

Discovery MUST be confined to `$GITHUB_WORKSPACE`. Manifest paths that are absolute or that escape the workspace root MUST be rejected, and the scan MUST NOT follow symbolic links out of the workspace.

**Requirement RCR3: Scoped Ownership Trust**

The scan MUST NOT relax git's dubious-ownership protection process-wide. Where a scanned repository must be read despite differing directory ownership (for example, the safe-outputs MCP server container reading clones created by the runner user), the implementation MUST scope the `safe.directory` override to the single read-only `git config --get remote.origin.url` invocation, and MUST NOT mutate the process environment. Durable trust MAY be granted only to the resolved checkout directory, after allowlist validation, at the point of the git write operations.

**Requirement RCR4: Read-Only Discovery**

Discovery MUST use git commands that neither execute repository-supplied programs nor mutate repository state. Commands that run hooks, pagers, filesystem monitors, or credential helpers MUST NOT be used to identify a scanned repository.

**Requirement RCR5: Remote Host Constraint**

A scanned repository MUST be bound to an `owner/repo` slug only when its `remote.origin.url` names the GitHub instance the workflow runs against (the host of `GITHUB_SERVER_URL`, or `github.com`). Remotes on any other host MUST be ignored by the scan, so that a planted repository configuration cannot claim an allowlisted slug. Manifest entries are exempt because they originate in the trusted checkout pipeline; runtime entries MUST first pass the metadata and authorization checks below.

**Requirement RCR6: Allowlist Precedence**

Cross-repository allowlist validation (SP6, SP7) MUST succeed before a discovery result is used and before any push, so that discovery can never widen the configured target set.

**Requirement RCR7: Non-Disclosing Failures**

When resolution fails, the error returned to the agent MUST identify the requested slug and the supported remediation (a `checkout:` entry or a workspace clone) and MUST NOT include scanned filesystem paths or credentials.

#### 9.6.1 Runtime Repository-List Checkouts

The multi-repository requirements in this subsection apply only to `checkout:` entries with literal `multi: true`, including those consumed by `create_pull_request` and `push_to_pull_request_branch`. The [Checkout Behavior Specification](/gh-aw/specs/checkout-behavior-specification/#runtime-repository-lists) defines the complete parsing and merge contract. Checkout authorization and safe-output target authorization are separate: permission to check out a repository MUST NOT grant permission to write to it.

**Requirement RCR8: Trusted Policy and Explicit Selection**

Only literal `multi: true` MUST enable repository-list expansion; selectors and `allowed-repos` alone MUST NOT enable it. With multi omitted or false, an explicit `repository` or `repo` MUST resolve to exactly one `owner/repo` slug, validated before checkout in both agent and safe-output jobs. Empty, malformed, wildcard, or multiple resolved slugs, including duplicates, MUST fail. Single-repository expressions MUST NOT require the multi-mode allowlist, visibility preflight, private-target opt-in, non-root prefix, or explicit App scope; normal LFS, submodule, `current`, and `wiki` behavior MUST remain available. Multi-only policy fields MUST NOT constrain these checkouts. Single and multi entries MUST NOT merge across modes.

With `multi: true`, every repository selector MUST require `checkout.allowed-repos` at compilation, including a literal or the standalone `${{ github.repository }}` expression. Repository selectors MUST NOT contain wildcards. Policies MAY contain scoped wildcards but MUST NOT permit every repository. Policy expressions MUST be direct trusted configuration-variable references, such as `${{ vars.ALLOWED_REPOS }}` or `${{ vars['ALLOWED_REPOS'] }}`; caller-controlled and computed policy expressions MUST fail compilation. Expression results MUST be treated as data, not executable script text. These checkout mode choices MUST NOT weaken any safe-output write-target authorization or other independent workflow security control.

**Requirement RCR9: Complete, Bounded Preflight**

Selected newline-separated slugs MUST be deduplicated case-insensitively. Each entry MUST enforce its positive literal `max-repos` limit, defaulting to 10, before metadata requests or checkout generation; oversized lists MUST fail in full rather than truncate. An empty selection MUST NOT expand to the allowed set. The entire selected batch MUST pass allowlist, canonical-name, metadata, visibility, and path checks before any selected checkout begins. Canonical names returned by GitHub MUST be revalidated against the policy.

Runtime entries MUST reject private/internal targets by default. The literal boolean `allow-private-repos: true` MAY enable them only when the hosting repository is private/internal; the flag MUST require `allowed-repos`, and malformed runtime values MUST fail before authenticated reads. Agent and safe-output jobs MUST enforce the same flag. Merged entries MUST use logical AND with omitted values treated as false, so imports cannot opt a main entry into private access. Public hosting repositories MUST NOT check out private or internal targets, even with this flag enabled, regardless of token access or `private-to-public-flows` settings. Unverifiable host or target metadata MUST fail closed.

**Requirement RCR10: Job-Local Finalized Manifests**

Agent and safe-output checkout jobs MUST derive `<prefix>/<canonical-owner>/<canonical-repo>` paths from a literal, non-root prefix and MUST build their own `${RUNNER_TEMP}/gh-aw/safeoutputs/checkout-manifest.json` after finalization. Each runtime manifest entry MUST contain its validated repository, workspace-relative path, and default branch. When the checkout branch runs, manifest construction MUST precede agent execution or repository-targeting handlers and MUST use the same condition as checkout preparation. Deep prefixes MUST remain resolvable through the manifest independently of workspace scan depth. The privileged job MUST NOT trust a manifest supplied or modified by the agent.

**Requirement RCR11: Entry Authentication and Privileged Fallback**

Runtime safe-output checkouts MUST preserve explicit per-entry PAT, read-App, and safe-output-App precedence, including configured missing-key fallbacks. Entries without an explicit credential MUST use the effective PR checkout fallback, including operation-specific PATs and the global safe-output App/PAT flow. That fallback MUST be resolved independently of other entries' scoped App credentials; fork-only `head-github-token` credentials MUST NOT become shared upstream credentials. Target metadata, checkout, and configured follow-up fetches MUST use the selected entry credential. Agent setup MUST NOT acquire safe-output-only App credentials. Static and hosting-repository checkout authentication MUST remain unchanged.

**Requirement RCR12: No Secondary Repository Fetches**

Runtime lists MUST reject enabled LFS and submodules at compilation and runtime, irrespective of host visibility. Generated actions MUST hardcode `lfs: false` and `submodules: false`; configured follow-up fetches MUST explicitly pass `--no-recurse-submodules`, including when repository-local Git configuration requests recursion. Repository `.gitmodules` content MUST remain unchanged. These guarantees cover generated checkout/finalization steps, not independently invoked tooling.

**Requirement RCR13: Credential Finalization Boundary**

Before agent execution, finalization MUST explicitly clean and independently verify the Git configuration of every validated runtime checkout and any nested submodule Git configuration, including deep prefixes outside discovery bounds. Missing configurations, symlinked configuration paths, failed cleanup, and residual credentials MUST fail closed before the engine starts. Safe-output finalization MUST retain the intended authenticated-write credentials within the trusted job instead of applying agent credential stripping.

**Requirement RCR14: Trusted Failure Reporting**

Preparation and finalization failures MUST record a controlled checkout diagnostic and fail the checkout job. When agent failure reporting is enabled, the conclusion handler MUST include known agent or safe-output checkout failures in the failure issue, even when no agent jobs were recorded. Unexpected underlying errors MUST produce generic controlled diagnostics; credentials and arbitrary dependency error text MUST NOT be copied into failure issues.

**Requirement RCR15: Staged Checkout Isolation**

Staged safe-output processing MUST NOT emit runtime checkout, checkout-App, or manifest steps that depend on skipped checkout preparation. Preview handlers MUST NOT perform checkout-backed writes. Compilation MUST still enforce the checkout policy contract.

#### 9.6.2 Bounded Formal Reference Model

[`RuntimeRepositoryCheckout.tla`](https://github.com/github/gh-aw/blob/main/specs/workflow-security/RuntimeRepositoryCheckout.tla) models explicit multi-mode classification, single-repository runtime cardinality validation, the compiler decision, complete-batch preflight, job-local finalization, manifest-before-consumer ordering, credential-source precedence, staged isolation, and known-failure reporting. The existing workflow-security checker runs exhaustive bounded safety checks, deliberate guard mutations, and reachability witnesses. This is not a proof of expression parsing, wildcard matching, Git internals, filesystem confinement, GitHub token grants, or arbitrary privileged scripts; those obligations remain covered by compiler/runtime conformance tests.

### 9.7 Private-to-Public Flow Containment

Safe-output processing MUST preserve the default separation between data read from private repositories and public logs or repositories. The `tools.github.private-to-public-flows` compiler setting is an explicit opt-out from this protection and does not weaken safe-output target authorization.

**Requirement PPF1: Default Sink Visibility**

When a workflow can process private data, the gateway MUST enforce public sink visibility restrictions unless `private-to-public-flows` is explicitly configured. The default MUST NOT permit an agent to select a public destination for private data solely because the destination is reachable with the workflow token.

**Requirement PPF2: Compiler Enforcement**

The compiler MUST reject `tools.github.private-to-public-flows` in strict mode for both the blanket `allow` form and the server-ID list form. In non-strict mode, the compiler MUST emit a security warning that identifies public Actions logs and public destinations as exposure channels.

**Requirement PPF3: Server-ID Validation**

When the server-ID list form is used, every ID MUST resolve to a declared MCP server before the workflow is compiled. Unknown IDs MUST be rejected regardless of strict-mode setting.

**Requirement PPF4: Target Authorization Preservation**

An accepted opt-out MUST NOT bypass safe-output target authorization. Repository allowlists, per-type allowlists, permission checks, content validation, and audit recording MUST continue to apply to every safe-output operation.

---

## 10. Execution Guarantees

### 10.1 Atomicity

**Single-Item Operations**: Complete success or complete failure (no partial state).

**Batch Operations**: Best-effort semantics; partial success reported.

### 10.2 Ordering

Operations execute in:

1. NDJSON file order
2. Type grouping (same type together)
3. System types last (noop, report_missing_tool, report_missing_data, report_incomplete)

### 10.3 Idempotency

**Idempotent Operations**:

- add_labels (adding present label)
- remove_labels (removing absent label)
- hide_comment (hiding hidden comment)

**Non-Idempotent Operations**:

- create_issue
- create_discussion
- add_comment

### 10.4 Error Handling

**Fail-Safe Principle**: One operation's failure doesn't prevent others from attempting.

**Error Reporting**: All errors collected; execution summary reports per-type results.

### 10.5 Warn-Mode Threat Detection Failure Policy

When threat detection executes in `warn` mode and reports a threat signal for a safe output, implementations MUST apply a type-specific fallback policy before any safe output side effect is committed.

**Requirement WTD1 (Reviewable Annotation)**: For safe output types classified as **Reviewable** in Table WTD-A, implementations MUST convert the output into a review-first artifact that includes all of the following when threat detection reports an actual threat verdict (`threat_detected`):

1. A prominent caution section:

   > [!CAUTION]
   > agentic threat detected
   > Threat detection flagged this output in warn mode. Manual review is REQUIRED before any follow-up automation.

2. A visible threat label string: `agentic threat detected`.
3. An XML comment marker in emitted markdown content: `<!-- gh-aw-threat-detected -->`.
4. Detector-defined threat types from the boolean verdict fields: `prompt_injection`, `secret_leak`, and `malicious_patch`. Public warnings, failure notifications, tracking comments, and review messages MUST describe only the fields set to `true`, using framework-authored labels. They MUST NOT publish detector-generated explanations or agent text as threat details. If the types are unavailable, the message MUST say they were not reported rather than infer a finding. Tooling failures MUST remain distinct from threat findings.

The configurable `detection-failure` template can use `{reason_text}` for a framework-authored description and `{threat_kinds}` for the comma-separated category identifiers (`unknown` when unavailable). Warn-mode detection warnings use framework-provided templates and are not configurable through the safe-outputs messages setting.

**Requirement WTD1a (Threat Engine Error Annotation)**: When warn-mode threat detection produces a tooling-failure reason (`agent_failure` or `parse_error`) instead of a real threat verdict, including when the detection execution step itself failed, implementations MUST emit a review-first artifact with all of the following. A warn-mode detection conclusion of `failure` with a tooling-failure reason MUST be handled as `warning` and MUST NOT be treated as a passed detection:

1. A prominent warning section:

   > [!WARNING]
   > **Threat detection engine error**
   >
   > Threat detection could not complete its analysis due to a tooling error. This is not a security finding.

2. A visible warning label string: `Threat detection engine error`.
3. An XML comment marker in emitted markdown content: `<!-- gh-aw-threat-engine-error -->`.

**Requirement WTD2 (Convertible Fallback)**: For safe output types classified as **Convertible**, implementations MUST transform the operation into the mapped Reviewable type before execution. For this specification, `push_to_pull_request_branch` (also referred to as `update-pull-request-branch`) MUST fall back to `create_pull_request` with the WTD1 or WTD1a review annotation that matches the detection reason.

**Requirement WTD3 (Non-Reviewable Abort)**: For safe output types classified as **Abort**, implementations MUST NOT apply the original safe output. Implementations MUST activate a threat-detected code path, emit an explicit failure summary, and return a machine-readable threat-detected error outcome.

**Requirement WTD4 (Enforceable Pull Request Merge Gate)**: When `create_pull_request` has a nonempty `detectionCaution`, including WTD1a detection engine errors and WTD2 conversions, or protected-files `request-review` requires independent review, implementations MUST NOT enable auto-merge unless trusted, live evidence establishes an enforceable human approval or blocking review policy for the target pull request. The policy MUST prevent merging until an independent human reviews the affected changes and MUST apply to the automation identity without bypass. Missing, inaccessible, or inconclusive policy evidence MUST leave auto-merge disabled.

A caution annotation, threat label, requested reviewer, or successful `REQUEST_CHANGES` API response alone MUST NOT count as evidence of an enforceable policy. If the required review fails because the bot authored the pull request, or for any other reason, implementations MUST fail closed or require an independent reviewer; a `COMMENT` fallback MUST NOT replace the only security gate while allowing auto-merge. The created pull request MAY remain available for manual review, but the handler MUST explicitly report that auto-merge was withheld and that independent review is required.

The current `create_pull_request` handler does not verify repository review-policy enforcement and therefore conservatively withholds auto-merge whenever detection caution or protected-files `request-review` requires independent review, even if a reviewer was requested or `REQUEST_CHANGES` succeeded. It also withholds auto-merge after any required `REQUEST_CHANGES` failure and does not retry that review as `COMMENT`.

**Table WTD-A: Warn-Mode Threat Detection Failure Policy by Safe Output Type**

| Safe output type | Warn-mode failure policy |
|---|---|
| `create_issue` | Reviewable |
| `create_issue_artifact` | Abort |
| `add_comment` | Reviewable |
| `create_pull_request` | Reviewable |
| `noop` | Abort |
| `comment_memory` | Reviewable |
| `update_issue` | Reviewable |
| `close_issue` | Abort |
| `link_sub_issue` | Abort |
| `create_discussion` | Reviewable |
| `update_discussion` | Reviewable |
| `close_discussion` | Abort |
| `update_pull_request` | Reviewable |
| `close_pull_request` | Abort |
| `approve_workflow_run` | Abort |
| `merge_pull_request` | Abort |
| `mark_pull_request_as_ready_for_review` | Abort |
| `push_to_pull_request_branch` | Convertible (`create_pull_request`) |
| `create_pull_request_review_comment` | Reviewable |
| `submit_pull_request_review` | Reviewable |
| `resolve_pull_request_review_thread` | Abort |
| `reply_to_pull_request_review_comment` | Reviewable |
| `add_labels` | Abort |
| `remove_labels` | Abort |
| `add_reviewer` | Abort |
| `assign_milestone` | Abort |
| `assign_to_agent` | Abort |
| `assign_to_user` | Abort |
| `unassign_from_user` | Abort |
| `hide_comment` | Abort |
| `create_project` | Abort |
| `update_project` | Abort |
| `create_project_status_update` | Reviewable |
| `update_release` | Reviewable |
| `upload_asset` | Abort |
| `dispatch_workflow` | Abort |
| `create_code_scanning_alert` | Reviewable |
| `autofix_code_scanning_alert` | Abort |
| `create_agent_session` | Abort |
| `report_missing_tool` | Reviewable |
| `report_missing_data` | Reviewable |
| `report_incomplete` | Reviewable |

**Compliance Testing**:

- **T-WTD-001**: Reviewable outputs include the threat-appropriate annotation: WTD1 CAUTION block/label/marker for `threat_detected`, or WTD1a WARNING block/label/marker for `agent_failure` and `parse_error`.
- **T-WTD-002**: `push_to_pull_request_branch` in warn-mode threat failure is converted to `create_pull_request`.
- **T-WTD-003**: Abort-class outputs are not applied and produce threat-detected error outcomes.
- **T-WTD-004**: Detection caution prevents auto-merge without verified enforceable policy, including when reviewer requests and `REQUEST_CHANGES` succeed, for every enabled merge strategy and for threat verdicts and detection engine errors.
- **T-WTD-005**: Own-PR and other required-review failures leave auto-merge disabled, never downgrade the only security gate to `COMMENT` and merge, and emit independent-review guidance. Ordinary pull requests without any independent-review requirement or review failure retain configured auto-merge behavior. Regression evidence: `actions/setup/js/create_pull_request.test.cjs`.
- **T-WTD-006**: Protected-files `request-review` prevents auto-merge even when `REQUEST_CHANGES` succeeds and emits independent-review guidance; ordinary pull requests without any independent-review requirement retain configured auto-merge behavior.

### 10.6 Edge Case Behavior

This section defines required behavior for unusual or boundary conditions.

**Empty Operations**

*Scenario*: NDJSON artifact contains zero operations

*Behavior*:

- Safe output job MUST succeed (exit code 0)
- Job summary SHOULD display: "✅ No operations to process"
- No GitHub API calls are made
- No errors are raised

*Rationale*: Empty operations are valid (agent may determine no action is needed).

**Zero Max Limit**

*Scenario*: Configuration specifies `max: 0` for a safe output type

*Behavior*:

- Type is DISABLED (MCP tool is not registered)
- Attempts to invoke disabled type MUST return MCP error:

  ```json
  {"error": {"code": -32601, "message": "Method not found"}}
  ```

- No configuration is generated for disabled types

*Rationale*: `max: 0` is an explicit disable signal.

**API Rate Limiting**

*Scenario*: GitHub API returns 429 (rate limit exceeded) or 403 with X-RateLimit-Remaining: 0

*Behavior*:

- Processor MUST retry with exponential backoff:
  - 1st retry: After 60 seconds
  - 2nd retry: After 120 seconds  
  - 3rd retry: After 240 seconds
- After 3 retries, MUST fail with E010 error
- Error details MUST include rate limit reset time from `X-RateLimit-Reset` header

*Rationale*: Transient rate limits should not fail workflows unnecessarily.

**Workflow Cancellation**

*Scenario*: Workflow is manually cancelled during agent execution

*Behavior*:

- Safe output job MUST NOT execute if artifact upload was interrupted
- Partial NDJSON artifacts MUST NOT be processed
- GitHub Actions automatically handles cleanup
- No additional logic required in handlers

*Rationale*: GitHub Actions cancellation is handled at platform level.

**Concurrent Workflow Runs**

*Scenario*: Multiple workflow runs execute concurrently for the same workflow

*Behavior*:

- Each run operates independently
- Max limits are per-run (NOT global across runs)
- No coordination or locking between runs
- Operations in separate runs do NOT affect each other's limits

*Rationale*: Simplicity and avoiding distributed coordination complexity.

**Malformed NDJSON**

*Scenario*: NDJSON artifact contains invalid JSON on one or more lines

*Behavior*:

- Parser MUST skip invalid lines with warning
- Valid lines MUST be processed
- Job summary MUST show: "⚠️ Skipped N malformed entries"
- Invalid lines MUST be logged to STDERR

*Rationale*: Partial failure should not prevent valid operations from executing.

**Missing Artifact**

*Scenario*: Safe output job cannot download artifact (artifact not found)

*Behavior*:

- Job MUST fail with clear error message
- Error MUST suggest checking agent job completion
- Exit code MUST be non-zero

*Rationale*: Missing artifact indicates upstream failure that must be addressed.

**Duplicate Temporary IDs**

*Scenario*: Multiple operations use the same `temporary_id`

*Behavior*:

- First operation using the ID succeeds and establishes mapping
- Subsequent operations using the same ID MUST reference the first operation's result
- If this creates ambiguity (e.g., two issues both want to be "aw_parent"), MUST reject with E005

*Rationale*: Deterministic behavior prevents confusion.

**Replay Authorization with Custom Repository Roles**

*Scenario*: A user manually replays safe outputs through the Agentic Maintenance workflow in a repository that uses custom organization repository roles.

*Behavior*:

- Implementations MUST authorize replay only for actors whose effective standard repository role is exactly `admin` or `maintain`.
- When GitHub reports a custom repository role name, implementations MUST resolve authorization from the inherited standard role metadata supplied by GitHub, not from the custom role name string.
- Implementations MUST NOT infer exact authorization from the legacy `permission` bucket alone, because that bucket may collapse `maintain` to `write` and `triage` to `read`.
- If the inherited standard role for a custom repository role cannot be resolved, the replay request MUST be rejected.

*Rationale*: This preserves exact-match authorization semantics for standard roles while still permitting custom organization roles that inherit an authorized standard role.

### 10.7 Threat Detection Input Provenance

Threat detection compares agent output against the workflow's intent. The agent job can write to its own artifact, so a detector that reads intent from that artifact can be steered by the output it is meant to judge. The requirements below keep the intent reference outside agent control.

**Requirement TDP1 (Intent Source)**: The detection job MUST take the workflow prompt, prompt template, prompt import tree, `aw_info.json`, and `models.json` only from the activation job's artifact. It MUST extract that artifact into a directory separate from the agent artifact and MUST NOT read these files from the agent artifact, including as a fallback.

**Requirement TDP2 (Evidence Source)**: Structured agent output, patches, bundles, and comment-memory files MUST come from the agent artifact and MUST be presented to the detector as evidence under analysis, not as workflow intent.

**Requirement TDP3 (Deferred Runtime Values)**: When the activation prompt retains `__GH_AW_DEFERRED_*__` placeholders for outputs of jobs that run between activation and the agent, the detection job MUST depend on those producer jobs, read the same job outputs the agent received, and stage each value as a separately labelled untrusted runtime input. Staging MUST reject symlinks and unexpected names. Deferred values MUST NOT be substituted into the intent reference.

**Requirement TDP4 (Fail-Closed Preparation)**: When an activation job exists, preparation MUST fail the detection job if the activation download did not succeed, or if the staged prompt is missing, empty, not a regular file, a symlink, or not byte-identical to the activation prompt. Preparation MUST clear the detection input directory before staging. This failure MUST block safe outputs even in `warn` mode, and MUST NOT be converted into a pass by `continue-on-error`. The identity check also rejects a setup action revision that does not implement this staging contract.

**Requirement TDP5 (Gated Execution)**: Detector execution, verdict publication, and custom detection steps and post-steps that use the default condition MUST require successful preparation. Custom steps with an explicit `if:` keep their own condition so cleanup can still run.

**Requirement TDP6 (Metadata Restoration)**: After the agent artifact is downloaded, the detection job MUST restore `aw_info.json` and `models.json` into the shared runtime directory from the activation artifact in a step that always runs. Existing copies MUST be removed first, and only regular, non-symlink files MAY be copied.

**Requirement TDP7 (Omitted Activation)**: If a compiled workflow has no activation job, the detection job MUST NOT depend on or download an activation artifact, MUST stage no prompt, and MUST run with workflow intent marked unavailable. It MUST NOT fall back to the agent artifact's prompt copy, and preparation MUST fail if any prompt is staged.

**Conformance Tests**:

- `TestDetectionJobSeparatesActivationAndAgentArtifacts`, `TestDetectionJobWithoutActivationJob` (`pkg/workflow/threat_detection_job_test.go`)
- `TestPrepareDetectionFilesStep*`, `TestCustomThreatDetectionStepsGuardCondition`, `TestThreatDetectionExecutionRequiresPreparedInputs` (`pkg/workflow/threat_detection_steps_test.go`)
- `actions/setup/sh/prepare_threat_detection_files_test.sh` (covers `prepare_detection_inputs.sh` and `restore_detection_activation_metadata.sh`)

The bounded [`CompiledWorkflow.tla`](https://github.com/github/gh-aw/blob/main/specs/workflow-security/CompiledWorkflow.tla) model checks the `DetectionIntentProvenance` invariant, with an `agent-intent` synthetic negative control in which detection reads intent from the agent artifact. It does not prove refinement of the compiled steps.

---

## 11. Cache Memory Integrity

### 11.1 Overview and Motivation

The cache-memory subsystem provides agents with a persistent filesystem share backed by GitHub Actions cache. Prior to this specification version, caches used a flat directory structure with no integrity provenance. This allowed a `none`-integrity agent to write data into a shared cache store that was subsequently restored and consumed by a higher-integrity run—a Bell-LaPadula write-up violation (Threat T6).

This section specifies the integrity-aware cache architecture that prevents cross-integrity cache contamination while preserving the ability for lower-integrity runs to read data produced by higher-integrity runs (read-down semantics).

**Design Goals**:

1. **Write isolation**: Data written at integrity level *L* MUST NOT be visible to a run at integrity level *H* where trust(*H*) > trust(*L*) (no write-up).
2. **Read-down access**: A run at integrity level *L* MAY read data produced by runs at higher integrity levels (read-down is permitted and expected).
3. **Policy binding**: A cache entry MUST be invalidated when the guard policy changes, preventing data inherited under one policy from being consumed under a different, potentially more permissive policy.
4. **Transparency**: The agent MUST remain unaware of the git repository structure within the cache directory. The agent reads and writes plain files as normal.
5. **Migration**: Legacy flat-file caches (with no `.git` directory) MUST be automatically imported onto the `merged` integrity branch on first use.

### 11.2 Integrity Levels

Four integrity levels are defined, ordered from highest to lowest trust:

| Level | Description |
|-------|-------------|
| `merged` | Content that has passed code review and been merged into the default branch |
| `approved` | Content from pull requests that have been reviewed and approved |
| `unapproved` | Content from open, un-approved pull requests |
| `none` | Content from workflows without a configured guard policy |

The ordering MUST be: `merged` > `approved` > `unapproved` > `none`.

### 11.3 Integrity-Aware Cache Key Format

**Requirement CI1: Integrity-Scoped Keys**

All cache-memory keys MUST include the integrity level and policy hash as prefixes, in the following format:

```
memory-{integrityLevel}-{policyHash}-[{cacheID}-]{workflowID}-{runID}
```

Where:

- `{integrityLevel}` is the `min-integrity` value from the guard policy, or `none` when no guard policy is configured.
- `{policyHash}` is the 8-character hex prefix of the SHA-256 policy hash (see Section 11.4), or the sentinel string `nopolicy` when no guard policy is configured.
- `{cacheID}` is the user-defined cache identifier. The `default` cache ID MUST be omitted from the key to maintain a clean format.
- `{workflowID}` is the sanitized workflow identifier (`GH_AW_WORKFLOW_ID_SANITIZED`).
- `{runID}` is the GitHub Actions run identifier (`github.run_id`).

**Examples**:

```
# Default cache, with guard policy (min-integrity: unapproved, 8-char policy hash)
memory-unapproved-7e4d9f12-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}

# Default cache, no guard policy
memory-none-nopolicy-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}

# Named "session" cache, no guard policy
memory-none-nopolicy-session-${{ env.GH_AW_WORKFLOW_ID_SANITIZED }}-${{ github.run_id }}
```

**Requirement CI2: Restore Key Cascade**

Restore keys MUST use the same integrity-scoped prefix so that a partial key match never crosses integrity level boundaries:

```
restore-keys: |
  memory-{integrityLevel}-{policyHash}-{workflowID}-
  memory-{integrityLevel}-{policyHash}-
  memory-
```

The final fallback `memory-` entry exists solely to allow migration from legacy (non-scoped) caches and MUST be removed in a future major version.

### 11.4 Policy Hash Computation

**Requirement CI3: Deterministic Policy Hash**

The policy hash MUST be computed as the first 8 characters of the lowercase hex SHA-256 digest of a canonical policy string, constructed as follows:

1. For each of the following fields, produce a canonical value:
   - `blocked-users`: Lowercase, sort, deduplicate. If specified as a GitHub Actions expression (e.g., `${{ github.event.sender.login }}`), prefix the raw expression with `expr:` (e.g., `expr:${{ github.event.sender.login }}`).
   - `min-integrity`: Use the literal string value.
   - `repos`: If a string (`"all"` or `"public"`), lowercase. If an array, lowercase all entries, sort, and deduplicate.
   - `trusted-bots`: Reserved for future use; always empty.
   - `trusted-users`: Reserved for future use; always empty.

2. Concatenate the fields in the fixed order shown below, each followed by a newline:

   ```
   blocked-users:{canonicalBlockedUsers}\n
   min-integrity:{minIntegrity}\n
   repos:{canonicalRepos}\n
   trusted-bots:\n
   trusted-users:{canonicalTrustedUsers}
   ```

3. Compute SHA-256 over the UTF-8 encoding of the canonical string.
4. Take the first 8 characters of the lowercase hexadecimal representation.

**Requirement CI4: Sentinel for No-Policy Workflows**

Workflows without a configured `min-integrity` field MUST use the sentinel string `nopolicy` in place of the policy hash.

**Rationale**: The sentinel avoids hash computation for the common case of no guard policy and is visually distinguishable from a genuine policy hash in cache key inspection.

### 11.5 Git-Backed Integrity Branching

The cache-memory directory MUST be a Git repository when integrity branching is active. The `.git` directory rides along within the GitHub Actions cache tarball, persisting integrity branch history across workflow runs.

**Repository Structure**:

```
/tmp/gh-aw/cache-memory/
├── .git/               ← Git metadata (integrity branches, history)
│   └── refs/heads/
│       ├── merged
│       ├── approved
│       ├── unapproved
│       └── none
├── file-written-by-merged-run.json
└── file-written-by-unapproved-run.txt
```

**Agent Transparency**:

The agent MUST see and interact with only the plain files in the working directory. The agent MUST NOT need knowledge of Git or the branching structure. File system operations (read, write, delete) behave normally from the agent's perspective.

**Requirement CI5: .git Directory Exclusion from Validation**

File validation steps that enforce allowed extensions, size limits, or other constraints MUST skip the `.git` directory. The Git metadata directory contains binary and extension-less files that are not agent-managed content.

### 11.6 Pre-Agent Setup (Integrity Checkout)

A setup step MUST execute after the cache is restored and before the agent runs. The reference implementation of this step is `actions/setup/sh/setup_cache_memory_git.sh` (informative). All conforming implementations MUST satisfy requirements CI6–CI9 regardless of the implementation mechanism.

**Requirement CI6: Git Repository Initialization**

If the restored cache directory does not contain a `.git` subdirectory (fresh or legacy cache), the implementation MUST:

1. Initialize a new Git repository on the `merged` branch.
2. Stage and commit all existing files (if any) as an `initial` commit. This migrates legacy flat-file caches automatically.
3. Create all four integrity branches (`merged`, `approved`, `unapproved`, `none`) from the same baseline commit.

**Requirement CI7: Integrity Branch Checkout**

After initialization (or if the repository already exists), the implementation MUST check out the branch corresponding to the run's `min-integrity` value. If `min-integrity` is absent, the `none` branch MUST be used.

**Requirement CI8: Merge-Down from Higher-Integrity Branches**

Before the agent executes, the implementation MUST merge all higher-integrity branches into the current branch, in descending trust order (highest first), using the `theirs` merge strategy (`-X theirs`) so that higher-integrity content takes precedence in conflicts.

The merge semantics table is:

| Run integrity | Branches merged in (read access) | Branches NOT merged in |
|---------------|----------------------------------|------------------------|
| `merged`      | (none — highest, no merge-down)  | `approved`, `unapproved`, `none` |
| `approved`    | `merged`                         | `unapproved`, `none` |
| `unapproved`  | `merged`, `approved`             | `none` |
| `none`        | `merged`, `approved`, `unapproved` | (none — reads all) |

**Requirement CI9: Merge Failure Handling**

If a merge from a higher-integrity branch fails for reasons other than "nothing to merge" or "already up-to-date", the implementation MUST abort the merge, restore the working tree to its pre-merge state, and exit with a non-zero status code to fail the workflow step.

### 11.7 Post-Agent Commit (Integrity Persistence)

A commit step MUST execute after the agent completes and before the cache is saved. The reference implementation is `actions/setup/sh/commit_cache_memory_git.sh` (informative). The step MUST execute regardless of whether the agent step succeeded or failed (i.e., unconditional execution, not gated on agent success).

**Requirement CI10: Agent Changes Committed**

The implementation MUST:

1. Stage all changes within the cache directory (`git add -A`).
2. Commit on the current integrity branch with a message of the form `run-{GITHUB_RUN_ID}`.
3. Allow empty commits (`--allow-empty`) so that runs that made no file changes still produce a commit marker in the branch history.

**Requirement CI11: Repository Compaction**

After committing, the implementation MUST invoke `git gc --auto` to prevent unbounded growth of the Git object database within the cache tarball.

**Requirement CI12: No-Repository Fallback**

If no `.git` directory is present at commit time (e.g., the setup step was skipped), the commit step MUST exit cleanly with a diagnostic message and MUST NOT fail the workflow.

### 11.8 Lifecycle Diagram

The following diagram illustrates the full per-run lifecycle:

```
GitHub Actions Cache Restore
        │
        ▼
setup_cache_memory_git.sh
  1. If no .git: git init -b merged, import files, create all branches
  2. git checkout {integrity}
  3. For each higher-integrity branch (descending):
       git merge {branch} -X theirs
        │
        ▼
Agent Execution
  (reads/writes plain files — unaware of git)
        │
        ▼
commit_cache_memory_git.sh  [if: always()]
  1. git add -A
  2. git commit --allow-empty -m "run-{run_id}"
  3. git gc --auto
        │
        ▼
GitHub Actions Cache Save
  (tarball includes .git directory with all integrity branches)
```

### 11.9 Compliance Requirements

| Requirement | Test ID | Level |
|-------------|---------|-------|
| CI1: Integrity-scoped cache keys | T-CI-001 | Required |
| CI2: Restore key cascade | T-CI-002 | Required |
| CI3: Deterministic policy hash | T-CI-003 | Required |
| CI4: Sentinel for no-policy workflows | T-CI-004 | Required |
| CI5: .git directory excluded from validation | T-CI-005 | Required |
| CI6: Git repository initialization | T-CI-006 | Required |
| CI7: Integrity branch checkout | T-CI-007 | Required |
| CI8: Merge-down from higher-integrity branches | T-CI-008 | Required |
| CI9: Merge failure handling | T-CI-009 | Required |
| CI10: Agent changes committed | T-CI-010 | Required |
| CI11: Repository compaction | T-CI-011 | Recommended |
| CI12: No-repository fallback | T-CI-012 | Required |

### 11.10 Migration from Legacy Flat-File Caches

Existing deployments using the pre-integrity cache format MUST expect a **cache miss** on the first run after upgrading to an implementation supporting this section.

**Legacy key format** (before this section):
```
memory-{workflowID}-{runID}
# Example: memory-my-workflow-12345678
```

**New key format** (this section):
```
memory-{integrityLevel}-{policyHash}-{workflowID}-{runID}
# Example (with policy):      memory-unapproved-7e4d9f12-my-workflow-12345678
# Example (without policy):   memory-none-nopolicy-my-workflow-12345678
```

The integrity level and policy hash prefixes are new components not present in legacy keys. Because the key formats differ, legacy cache entries will never match the new restore keys, resulting in a one-time cache miss.

*Rationale*: Legacy cache data has no integrity provenance. Blindly consuming legacy data under the new integrity model would provide no security guarantee. The automatic migration path in Requirement CI6 handles any residual files from the old format by importing them to the `merged` branch on first initialization.

Operators SHOULD communicate this expected one-time cache miss to their teams to avoid confusion during upgrade.

---



**Required for Full Conformance**:

- [ ] Security Architecture
  - [ ] Privilege separation enforced
  - [ ] Artifact-based communication
  - [ ] Threat mitigations implemented
  - [ ] Security properties maintained

- [ ] Configuration
  - [ ] All global parameters supported
  - [ ] Type-specific parameters supported
  - [ ] Inheritance rules followed
  - [ ] Compilation-time validation

- [ ] Universal Features
  - [ ] Max limit enforcement
  - [ ] Staged mode preview generation
  - [ ] Footer injection
  - [ ] Content sanitization pipeline

- [ ] Safe Output Types
  - [ ] Mandatory: create_issue, add_comment, create_pull_request, noop, report_missing_tool, report_missing_data, report_incomplete
  - [ ] Optional types documented if unsupported

- [ ] Protocol
  - [ ] stdio container transport (containerized MCP server in `gh-aw-node` image)
  - [ ] MCP tool invocation
  - [ ] NDJSON persistence

- [ ] Content Security
  - [ ] Schema validation
  - [ ] Domain filtering
  - [ ] Sanitization pipeline

- [ ] Execution Guarantees
  - [ ] Atomicity for single-item operations
  - [ ] Best-effort for batch operations
  - [ ] Fail-safe error handling

---

## Appendix B: Security Considerations

### Attack Surface Analysis

**Entry Points**:

1. Agent-provided tool arguments
2. Configuration in frontmatter
3. GitHub API responses

**Trust Boundaries**:

- Agent context (untrusted)
- MCP Gateway (semi-trusted)
- Safe output processor (trusted)
- GitHub API (trusted)

### Mitigation Effectiveness

Detailed threat analysis and mitigation effectiveness assessment for all five primary threats (see Section 3.2).

---

## Appendix C: Implementation Guidance

### Recommended Practices

1. **Conservative Limits**: Start with minimal max values
2. **Staged Mode Development**: Test workflows in preview mode first
3. **Explicit Domain Lists**: Use restrictive domain filtering
4. **Expires for Temporary Resources**: Auto-close temporary issues

### Common Pitfalls

1. **Unlimited Max**: Removes important safety constraint
2. **Permissive Domains**: Loses URL filtering protection
3. **Cross-Repo Without Allowlist**: Permits arbitrary targets
4. **Disabled Footers**: Reduces transparency

---

## Appendix D: Normative References

- **RFC 2119**: Key words for RFCs (MUST, SHALL, etc.)
- **JSON Schema Draft 7**: JSON Schema specification
- **NDJSON**: Newline Delimited JSON format
- **MCP Specification**: Model Context Protocol

---

## Appendix E: Informative References

- **GitHub REST API**: <https://docs.github.com/rest>
- **GitHub Actions**: <https://docs.github.com/actions>
- **MCP Gateway Specification**: /gh-aw/reference/mcp-gateway/

---

## Appendix G: Configuration Patterns

This appendix provides common configuration patterns for safe outputs.

### Pattern 1: Simple Issue Tracking

Basic configuration for automated issue creation:

```yaml
safe-outputs:
  create-issue:
    max: 1
    labels: [automated]
```

**Use case**: Single automated issue per workflow run with consistent labeling.

### Pattern 2: Multi-Type with Global Footer

Configuration with multiple output types sharing global settings:

```yaml
safe-outputs:
  footer: true  # Applied to all types
  
  create-issue:
    max: 3
    labels: [bug, automated]
  
  add-comment:
    max: 2
    hide-older-comments: true
```

**Use case**: Workflow creating multiple issues and comments with attribution footers.

### Pattern 3: Cross-Repository Operations

Secure cross-repository issue creation:

```yaml
safe-outputs:
  allowed-github-references:
    - owner/repo-a
    - owner/repo-b
  
  create-issue:
    max: 5
    target-repo: owner/repo-a
```

**Use case**: Creating issues in a central tracking repository from multiple workflow repositories.

**Security note**: Explicit allowlist prevents unauthorized repository targeting.

### Pattern 4: Staged Mode Development

Safe testing in preview mode:

```yaml
safe-outputs:
  staged: true  # Enable preview mode globally
  
  create-issue:
    max: 10  # Safe to set high in staged mode
  
  add-comment:
    max: 5
```

**Use case**: Testing workflow behavior without creating real GitHub resources.

**Workflow**: Test with `staged: true`, verify previews, then deploy with `staged: false`.

### Pattern 5: Type-Specific Allowlists

Fine-grained cross-repository control:

```yaml
safe-outputs:
  allowed-github-references: [owner/repo-a, owner/repo-b]
  
  create-issue:
    allowed-repos: [owner/repo-c]  # Overrides global
    max: 3
    
  add-comment:
    # No type-specific list, uses global: repo-a, repo-b
    max: 2
```

**Use case**: Different safe output types target different repositories.

**Security note**: Type-specific allowlists override global allowlists.

### Pattern 6: Domain Filtering for Security

Restrict URLs in safe output content:

```yaml
safe-outputs:
  allowed-domains:
    - github.com
    - "*.github.io"
    - docs.github.com
  
  create-issue:
    max: 5
```

**Use case**: Prevent agents from including unauthorized URLs in created content.

**Effect**: URLs to non-allowlisted domains are redacted during sanitization.

### Pattern 7: Temporary Resource Cleanup

Auto-close temporary issues:

```yaml
safe-outputs:
  create-issue:
    max: 10
    expires: 7  # Auto-close after 7 days
    labels: [temporary, automated]
```

**Use case**: Issues for transient notifications that should auto-clean.

**Implementation**: Scheduled workflow checks issue age and closes expired issues.

### Pattern 8: Review Comment Workflow

Pull request review automation with reply support:

```yaml
safe-outputs:
  create-pr-review-comment:
    max: 20
    
  submit-pr-review:
    max: 1
    
  reply-to-pull-request-review-comment:
    max: 10
    
  resolve-pr-review-thread:
    max: 10
```

**Use case**: Automated code review with inline comments, review replies, and thread resolution.

**Workflow**: Create review comments, submit bundled review, reply to reviewer feedback, resolve addressed threads.

### Pattern 9: Project Management

Automated project creation and updates:

```yaml
safe-outputs:
  create-project:
    max: 1
    
  update-project:
    max: 5
    
  create-project-status-update:
    max: 3
```

**Use case**: Creating and maintaining project boards automatically.

### Pattern 10: Grouped Issues with Parent

Create related issues under a parent:

```yaml
safe-outputs:
  create-issue:
    max: 10
    group: true
```

**Use case**: Workflow creates parent issue and multiple sub-issues linked via tasklists.

**Effect**: First issue becomes parent, subsequent issues link to it.

### Pattern 11: Least-Privilege Per-Output Apps

Assign separate GitHub Apps to outputs with different permission needs:

```yaml
safe-outputs:
  github-app:
    app-id: ${{ vars.GLOBAL_APP_ID }}
    private-key: ${{ secrets.GLOBAL_APP_PRIVATE_KEY }}

  add-comment:
    github-app:
      app-id: ${{ vars.ISSUE_APP_ID }}
      private-key: ${{ secrets.ISSUE_APP_PRIVATE_KEY }}
    target: ${{ github.event.issue.number }}
    max: 1

  dispatch-workflow:
    github-app:
      app-id: ${{ vars.ACTIONS_APP_ID }}
      private-key: ${{ secrets.ACTIONS_APP_PRIVATE_KEY }}
    workflows: [downstream.yml]
    max: 1
```

**Use case**: One workflow needs both issue-comment writes and workflow-dispatch writes, but repository policy requires separate Apps for those permission domains.

**Security note**:

- The global `github-app` remains the fallback for handlers without a type-specific override
- Each overridden handler receives its own installation token scoped to that handler's permissions only
- Shared/global app permissions exclude handlers that declare their own `github-app`

### Best Practices

**Start Conservative**:

- Begin with low `max` values
- Enable `staged: true` for testing
- Use explicit `allowed-repos` lists

**Use Domain Filtering**:

- Always configure `allowed-domains` when agents process external input
- Include only trusted domains

**Enable Footers**:

- Keep `footer: true` (default) for transparency
- Only disable when absolutely necessary

**Temporary Resources**:

- Use `expires` for transient issues
- Clean up with `close-older-issues` for superseded content

**Cross-Repository Security**:

- Use type-specific `allowed-repos` for fine-grained control
- Prefer explicit lists over broad permissions

---

## Appendix F: Document History

**Version 1.46.1** (2026-12-23):

- **Fixed**: Bind matching PR targets to event-captured heads and fail closed for missing evidence or floating-head checkout.

**Version 1.46.0** (2026-12-23):

- **Added**: Precise `allowed-labels` semantics for `create_issue`,
  `create_discussion`, and `create_pull_request`, including exact-name and
  simple-glob matching, independent skipping and logging of unmatched
  agent-supplied labels, preservation of workflow/framework labels, continued
  creation when no agent labels match, staged-preview behavior, and
  create-pull-request fallback-issue behavior.
- **Added**: `close_discussion.required-category` semantics requiring an exact
  category ID or case-insensitive category name/slug match before commenting or
  closing, including read-only staged validation.
- **Preserved**: Existing target authorization, sanitization, repository
  authorization, permission, staging, and failure-handling requirements.

**Version 1.45.0** (2026-12-23):

- **Added**: FA8–FA11 queue attribution semantics for driver-bound workers,
  including environment fallback outside native Claim execution, native Claim
  precedence, paired nonblank-identifier validation, inert code-span rendering,
  and preservation of `footer: false`.
- **Preserved**: Existing FA1–FA7 footer placement, formatting, provenance,
  configuration precedence, and security obligations.

**Version 1.44.3** (2026-12-21):

- **Clarified**: Section 5.4 bounds generated `excluded-files` Git pathspec
  expansion to 64 variants. Patterns requiring more than 64 variants MUST be
  rejected before the Git operation, with fail-closed error handling and no
  truncation or partial exclusion.
- **Preserved**: Protected-file exclusions and branch, ref, and repository
  allow-list semantics.

**Version 1.44.2** (2026-12-21):

- **Clarified**: File-selection glob semantics in Section 5.4. Whole `**/`
  segments match zero or more directories for `allowed-files`,
  `excluded-files`, repository-memory `file-glob` filters, `upload_artifact`
  filters, and memory JSON-schema file targets; generated Git exclude
  pathspecs apply the same semantics.
- **Preserved**: Protected-file exclusions and branch, ref, and repository
  allow-list semantics, including the existing directory requirement for
  `**/`.

**Version 1.44.1** (2026-12-20):

- **Clarified**: Section 7 `report_incomplete` uses canonical `reason`; documented internal `message` synonym normalization, canonical-field precedence, and non-public `x-synonyms` metadata.

**Version 1.44.0** (2026-12-19):

- **Added**: Inline `create_pull_request` artifacts, including the `temporary_id` and `artifacts` tool fields, the `max-artifacts` configuration limit, artifact input and snapshot constraints, temporary-ID substitution, threat-detection and repository-target requirements, per-artifact failure reporting, and staged-run publication prohibition.
- **Preserved**: Existing `create_pull_request` branch, repository, signing, transport-integrity, review, authorization, and pull-request creation obligations.
- **Added**: The `Unsigned Pushes from Runtime Checkouts` requirements for
  `create_pull_request` and `push_to_pull_request_branch`, covering
  manifest-identified `multi` or expression-based checkouts, use of the
  existing pull-request API credential only for the push, selected-path and
  effective fetch/push-origin verification, redirect disabling, and credential
  restoration on failure.

**Version 1.43.1** (2026-12-17):

- **Changed**: Sections 7.1 and 7.3 now specify case-sensitive path-segment semantics for `allowed-branches`: `*` does not match `/`, while `**` may match across `/`, aligning the formal specification with the implementation and reference guidance.

### Changelog Alignment (Reviewer, Status-Comment, and Hardening Updates)

**Version 1.42.0** (2026-12-16):

- **Added**: SCD-004 requirements for recovering a new signed GraphQL `create_pull_request` publication after a lost server, transient, or fetch acknowledgement only when the unique publication trailer, exact parent, GitHub-verified signature, exact message, exact transformed tree delta, and stable branch head are confirmed.

This specification revision aligns with directly relevant `CHANGELOG.md` entries and with the current reviewer/status-comment PR updates:

- **Commit 9d80a262**: safe-output field validation was hardened so normalized downstream payloads contain only schema/config-declared fields, unconditional agent-controlled `add_comment.comment_id` was removed, upload asset metadata is re-derived by the privileged job, and patch base metadata is embedded in the generated patch.
- **Commit 178ff313**: `add_comment.comment_id` was reintroduced only for workflows that configure `safe-outputs.add-comment.target: "*"` and provide a trusted `safe-outputs.add-comment.allows-comment-ids` allowlist containing the requested comment ID.
- **v0.40.1**: `add_comment` discussion handling was updated to auto-detect discussion context without requiring a `discussion` flag.
- **v0.40.1**: append-only status comment behavior was documented for smoke workflow execution.
- **Earlier changelog entry**: status comments were decoupled from default AI reaction behavior; explicit `on.status-comment` configuration is required when status comments are desired.
- **Earlier changelog entry**: `command` trigger was renamed to `slash_command` with deprecation compatibility.

**Version 1.43.0** (2026-12-16):

- **Specified**: `create_issue` Draft opt-in, selection, allowlist, native ID 0, grouped parent verification, and conformance coverage.

**Version 1.42.0** (2026-12-16):

- **Added**: Credentialed fork-backed `create_pull_request` creation disables maintainer edits on newly created upstream pull requests; same-repository creation, fork creation without a dedicated head credential, and existing pull request updates remain unchanged.

**Version 1.41.0** (2026-12-15):

- **Changed**: `create-pull-request` replaces reusable refs in place with a guarded update instead of deleting them; signed replacements stage commits before promotion and unsigned replacements use a lease.
- **Added**: Versioned compact previews for incremental bundle ranges containing a merge when no file exclusions are configured, including omission of commits reachable from an independently verified pre-run base commit. Linear ranges retain ordinary `format-patch` previews; both formats require independent privileged-job bundle validation.
- **Specified**: Merge handling for `patch-format: am` as one patch from the previous pull request head to the resolved tip tree; merge previews are not valid `git am` input.
- **Clarified**: Incremental `ENOBUFS` failures use the distinct `patch_too_large` diagnostic rather than an empty-change diagnostic.
- **Specified**: Both built-in container backends use the resolved Docker socket for rootless detection, retain a warning and runner-UID/GID fallback on detection failure, and drop all capabilities with `no-new-privileges` under rootless Docker. Rootful security options remain unchanged for compatibility.

**Version 1.40.0** (2026-12-09):

- **Added**: Opt-in `require-fresh-snapshot` semantics for `create_pull_request_review_comment` and `submit_pull_request_review`, including event-derived head/base binding, commit-id consistency, no-cache last-read validation before publication, stale and duplicate outcomes, bounded review lookup, retry eligibility, marker sanitization, and explicit non-atomic race limitations.
- **Preserved**: Existing review behavior when `require-fresh-snapshot` is omitted or `false`.

**Version 1.39.4** (2026-12-04):

- **Specified**: Wildcard-only discussion target overrides, effective temporary-ID deferral, routed triggering context, and frozen triggering resolution before external authorization for update and close.
- **Specified**: Repository dispatch authorizes concrete configured defaults and case-insensitive allowlist patterns, fails closed with empty allowlists, and preserves destination casing.
- **Added**: Bounded target-authorization TLA+ coverage, synthetic negative controls, reachability witnesses, and runtime regression mappings.

**Version 1.39.2** (2026-12-03):

- **Specified**: `approve_workflow_run` approval is bound to the workflow run head revision and requires complete changed-file evidence.
- **Specified**: Rename source paths are checked against protected-file rules, truncated or malformed file listings fail closed, and pull request head changes during validation block approval.

**Version 1.39.3** (2026-12-04):

- **Specified**: Safe-output staging copies pin source and destination directories, reject link-following reads, stream verified regular files in bounded chunks, and publish complete files atomically or fail closed.

**Version 1.39.1** (2026-12-03):

- **Specified**: Issue-intent label additions use the additive GraphQL `addLabelsToLabelable` mutation instead of `updateIssue` and label merge/recovery, preserving existing labels. Pull requests continue to fall back to the additive REST endpoint without intent metadata.

**Version 1.39.0** (2026-12-01):

- **Specified**: A shared runtime secret publication boundary for covered reports, manifests, sessions, summaries, and diagnostics, including overlap-safe handling of classic and stateless GitHub App installation tokens.
- **Clarified**: Failed summary redaction withholds content; durable-session screening rejects recognized credentials; unknown representations and unrelated output channels are not guaranteed safe.

**Version 1.38.1** (2026-12-01):

- **Specified**: Bare and angle-bracketed GFM email autolinks are neutralized by
  replacing `@` with `(at)` across mention modes, while allowed HTTPS
  destinations remain unchanged and code-region preservation follows the
  configured URL policy.
- **Specified**: The email-autolink sanitization transformation is inert after
  Markdown parsing and remains idempotent.

**Version 1.38.0** (2026-11-30):

- **Added**: §10.7 Threat Detection Input Provenance (TDP1-TDP7): detection intent comes only from the activation artifact, deferred runtime values are staged as untrusted inputs, preparation fails closed on a staging-contract mismatch, custom detection steps are gated on preparation, metadata is restored from activation, and an omitted activation job leaves intent unavailable rather than falling back to the agent's copy.

**Version 1.37.0** (2026-11-30):

- **Specified**: Steering completion summaries use only successfully applied, non-staged manifest items, exclude security advisories, preserve the direct pull-request fallback, deduplicate by canonical URL or stable resource identity, and split oversized summaries without closing the issue after a failed publication.

**Version 1.36.0** (2026-11-28):

- **Specified**: A narrowly scoped conclusion exception for collector-generated missing-terminal-output reports after confirmed PR head deletion during the run, without suppressing agent reports or independent failures.

**Version 1.35.0** (2026-11-26):

- **Added**: Optional `required-author` filters for `update_pull_request` and `push_to_pull_request_branch`, including case-insensitive GitHub author matching and `app/<slug>` GitHub App bot matching.
- **Specified**: Live-author validation MUST occur before update or push mutations, with mismatches skipped for `update_pull_request` and rejected before push for `push_to_pull_request_branch`.

**Version 1.34.0** (2026-11-26):

- **Specified**: `set_issue_status` target authorization, allowed planning statuses, current-state evidence, lifecycle permissions, duplicate relationship verification, and read-only staged previews.
- **Specified**: Initial native planning status validation and verification for `create_issue`.
- **Updated**: Publication metadata to 1.34.0.

**Version 1.33.0** (2026-11-25):

- **Specified**: `create_project_status_update` defaults to one update across configuration parsing, runtime validation, and handler execution. Object configuration requires `project` for project/token setup, while each agent message must independently include its own `project` field; `null` enables the defaults.
- **Updated**: Publication metadata to 1.33.0.

**Version 1.32.0** (2026-11-24):

- **Added**: Section 8.5, "Request-Continuation Routes," defining opt-in
  `workqueue`, `issue`, and `dispatch` routing, evidence binding, depth and
  message bounds, approval gating, default-branch dispatch, untrusted-input
  sanitization, and unknown-outcome handling.

**Version 1.31.1** (2026-11-23):

- **Clarified**: `report_incomplete` is based on inability to complete or publish the agent's assigned task, rather than the unresolved state of the subject examined.
- **Clarified**: Negative findings and human follow-up outcomes do not require `report_incomplete`; tool, authentication, permission, safe-output, essential-input/data, timeout, and external blockers remain incomplete outcomes.

**Version 1.31.0** (2026-11-19):

- **Specified**: JSON `job_id`, current-context W3C `traceparent`, and header-safe job baggage on authorization requests, without changing invocation digests or execution identity.
- **Clarified**: Job metadata is diagnostic only; authorities must allow the new request member, while OIDC issuance and response schemas remain unchanged.

**Version 1.30.0** (2026-11-18):

- **Added**: Opt-in, fail-closed safe-output invocation authorization through an external HTTPS authority authenticated with GitHub OIDC, with global, local, shared-import and repository-default requirements.
- **Specified**: Executor-bound authorization, staged-mode isolation, bounded consuming requests without automatic retries, durable pre-execution decision evidence and redacted OpenTelemetry spans.
- **Clarified**: Existing restrictions remain required; authorization covers a prepared invocation or reusable-workflow launch, not verified downstream effects or mandatory organization-wide enforcement.
- **Updated**: Publication metadata to 1.30.0.

**Version 1.29.26** (2026-11-13):

- **Specified**: `safe-outputs.update-issue.operation` workflow configuration with `append`, `prepend`, `replace`, and `replace-island` values.
- **Specified**: Body-operation precedence: explicit agent operation, workflow default, then `append`; body-disabled and no-body behavior is unchanged.
- **Updated**: Publication metadata to 1.29.26.

**Version 1.29.25** (2026-11-12):

- **Specified**: Shared authenticated-author validation for automatic comment replacement and managed comment-memory upserts, including effective-credential identity, lazy scoped lookup caching, and the API-identified bot fallback when identity is unavailable.
- **Clarified**: Bot type does not establish a specific App's ownership or make comment content trusted; managed memory payloads are excluded from framework metadata discovery and imported history values are validated independently.

**Version 1.29.24** (2026-11-12):

- **Clarified**: Imported safe-output configuration precedence for `steer` and `create-pull-request` fields; explicit local values take precedence and imported values apply only when local fields are omitted.
- **Added**: `create-pull-request.expires` to the type-specific extension documentation without changing the handler default.

**Version 1.29.23** (2026-11-11):

- **Specified**: `merge_pull_request` blocks protected-file changes by default using the shared creation rules and exclusions, complete live file evidence, and final revalidation for both live and staged execution.
- **Clarified**: Explicit `protected-files: allowed` disables only the changed-file gate; caution vetoes and other merge requirements remain enforced. Creation-only review and issue fallback policies are unsupported.

**Version 1.29.22** (2026-11-09):

- **Specified**: `push_to_pull_request_branch` classic-protection confirmation through GraphQL `Ref.refUpdateRule`, requiring explicit absence and fail-closed behavior without `Administration: read`.

**Version 1.29.21** (2026-11-08):

- **Specified**: AWF-resident invocation decision skips, conditional no-op recording, preservation of prior outputs and incomplete diagnostics, and failure abstention without decision retries.
- **Clarified**: Decision evidence is separate from executed attempts and does not authorize publication, prove completed work, or imply zero model usage.

**Version 1.29.20** (2026-11-07):

- **Specified**: Temporary-ID resolution recognizes Markdown-escaped and partially escaped hashes and underscores across dependency extraction, unresolved detection, replacement, supported URL patch handling, and artifact/project URL replacement.
- **Specified**: Implementations remove only escapes immediately preceding `#` or `_` for lookup and output, preserve unrelated escapes, leave unresolved or malformed references unchanged, and reject valid-prefix matching.
- **Clarified**: Issue-body and comment-memory rewrites apply the same normalization and complete-identifier requirements before replacement or comment upsert.
- **Updated**: Publication metadata to 1.29.20.

**Version 1.29.19** (2026-11-06):

- **Specified**: Effective runner UID and primary GID defaults for the built-in `safeoutputs` backend, preserving explicit users, configured HOME, and supplementary group arguments.
- **Required**: Owner-only (`0600`) no-follow writes for generated safeoutputs config, tools, metadata, validation, and output files, including replacements.
- **Added**: §7.0.4 specifies review prerequisites, publication-confirmed dependency success, bounded batch finalization and deferred retries without replay, and one explicit review per PR per run.
- **Preserved**: Fail-closed dependency handling and rejection of unsupported, delegated, staged, queued, or otherwise unconfirmed prerequisites.

**Version 1.29.18** (2026-11-06):

- **Added**: Issue artifact schemas, count and human-friendly UTF-8 size limits, sanitization, authenticated publication, staged previews, typed contracts, and partial-failure requirements for `create_issue`.
- **Added**: `artifacts[].path` is read into UTF-8 content by the unprivileged MCP backend before recording a body-only request, with guarded, bounded reads. The agent need not load or separately transfer the file; the privileged issue processor never reads agent-supplied paths.

**Version 1.29.17** (2026-11-06):

- **Required**: WTD4 and `create_pull_request` item 16 withhold auto-merge for detection caution, protected-files independent-review requirements, and required-review failures without verified enforceable approval policy.
- **Prohibited**: Downgrading the only required `REQUEST_CHANGES` security gate to `COMMENT` while continuing into auto-merge, including when the bot authored the PR.
- **Added**: T-WTD-004–006 regression requirements and user-facing auto-merge configuration caveats.
- **Required**: `merge_pull_request` item 10 vetoes retained detection and protected-file review notices, including historical advisory/dismissed reviews, without treating approvals or passing checks as resolution. Complete caution evidence and final revalidation apply to live, staged, and cross-repository merges; audit diagnostics remain minimized.

**Version 1.29.16** (2026-11-03):

- **Specified**: GP5c for resolved global-App token persistence on the default host PR checkout, preserving explicit checkout credentials, optional-App fallback, static additional checkouts, and agent-job isolation.
- **Required**: Work-queue reconciliation and App minting before shared PR checkout, without expanding App permissions or repository scope. Existing locks require recompilation.

**Version 1.29.15** (2026-11-02):

- **Added**: OGR-001–008 for local-only generation, descriptor-pinned raw staging, selected object packaging, complete-preview upload/publisher validation, and isolated monorepo-aware recovery.
- **Specified**: Four consolidated repository variables for bytes, objects, timeout, and fetch depths, with derived resource budgets across generation, gateway/nested containers, upload guards, and publishing, finite defaults, strict validation, and independent trusted publisher policy.
- **Preserved**: Exact incremental/dispatch baselines, fetch-before-import ordering, immutable uploads, ordinary publication policies, original diagnostics, and object-pack-aware manual instructions.
- **Extended**: Bounded recovery configuration/attempt invariants and synthetic controls, without claiming native thresholds or implementation refinement.
- **Specified**: Runner UID/GID and container-local writable HOME defaults for the safeoutputs backend, preserving explicit overrides and private staged-file/Claim-directory modes.
- **Clarified**: The container-to-host artifact handoff, retained asset guards, producer failures versus downstream publication cascades, and the limits of ownership and regression evidence. Adoption requires the fixed setup runtime, not a workflow lock or permission change.

**Version 1.29.14** (2026-10-31):

- **Clarified**: Handler token overrides exclude only permissions used solely through those credentials from every global App mint, while preserving job-level permissions and scopes for operations that still use the global credential.
- **Specified**: Dispatch-repository token overrides and generated-mint conformance coverage, including mixed-credential finalization, autofix, and cleanup.

**Version 1.29.13** (2026-10-18):

- **Added**: BGO-001–008 for offline bundle inspection, literal history-recovery opt-in, repository-specific credential roles, and bounded optional validation-baseline discovery.
- **Clarified**: Confirmed non-tip ancestors may reduce size accounting but cannot exempt protected files/history; only the exact pinned base tip grants that exemption.
- **Added**: A bounded Git-operation TLA+ model with shallow/full and opt-in/default-deny profiles, negative controls, and reachability witnesses in the pinned transport checker.

**Version 1.29.12** (2026-10-14):

- **Added**: PTI-001–007 for captured patch/bundle bytes, nonblocking regular-file checks, private snapshots, bounded integrity-check cost, trusted transformations, permanent retry classification, restricted Git cleanup, and safe diagnostics.
- **Specified**: Producer/consumer qualified repository identity and fail-closed ambiguous namespace selection, including mixed patch/bundle namespaces and unique legacy compatibility.
- **Clarified**: Integrity checks after awaited PR/issue creation, permanent-error rejection before custom retry classifiers, scoped bundle-rewrite rollback, and session-aware patch aborts.
- **Added**: Runtime regression mappings and a bounded transport lifecycle TLA+ model; no new compiler rule or token permission is introduced.
- Scoped RCR8-RCR15 multi-repository controls to literal `multi: true`; required single-selector runtime validation in both jobs when omitted/false, without list restrictions or changes to write authorization.
- Extended the bounded checkout model with explicit mode, single-selector rejection, negative controls, and reachability witnesses.

**Version 1.29.11** (2026-10-14):

- **Specified**: Explicit runtime `allow-private-repos` opt-in, default-deny private/internal selection, conservative merged policy, and the unconditional public-host prohibition across both checkout jobs.
- **Added**: Bounded TLA+ opt-in invariant, opt-in/public-host negative controls, and private/internal-host reachability witnesses.

**Version 1.29.10** (2026-10-14):

- **Specified**: Runtime repository-list policy provenance, bounded batch preflight, public-host visibility isolation, job-local finalized manifests, and effective safe-output checkout authentication.
- **Specified**: Secondary-fetch restrictions, verified agent credential cleanup, staged checkout isolation, and trusted failure reporting even without recorded agent jobs.
- **Added**: Bounded TLA+ reference-model coverage for the runtime checkout and safe-output boundary.

**Version 1.29.9** (2026-10-12):

- **Specified**: Successful stale-base rebases preserve attached `HEAD` and advance the named delivery branch; permitted git-push fallback delivers that rebased tip without broadening signing or fallback policy.
- **Added**: Shared signed commit delivery requirements and real-git conformance evidence for `create_pull_request` and `push_to_pull_request_branch`.

**Version 1.29.8** (2026-10-01):

- **Specified**: Issue-intent close failures MUST fail closed rather than bypassing review through the legacy close endpoint; only HTTP 404 and 501 responses MAY use the legacy endpoint as an availability fallback.
- **Updated**: Publication metadata to 1.29.8.

**Version 1.29.7** (2026-09-29):

- **Added**: Threat T8 "Private-to-Public Data Exposure" to Section 3.2, covering public Actions logs and public safe-output destinations.
- **Specified**: The compiler gate and target-authorization requirements for `tools.github.private-to-public-flows` opt-outs.
- **Updated**: Publication metadata to 1.29.7.

**Version 1.29.6** (2026-09-23):

- **Added**: Threat T7 "Workspace Checkout Spoofing" to Section 3.2, covering agent-planted repository configurations in `$GITHUB_WORKSPACE` that claim an allowlisted `owner/repo` slug.
- **Added**: Section 9.6 "Repository Checkout Resolution Integrity" with requirements RCR1–RCR7 (manifest precedence, workspace confinement, scoped ownership trust, read-only discovery, remote host constraint, allowlist precedence, non-disclosing failures).
- **Updated**: Publication metadata to 1.29.6.

**Version 1.29.5** (2026-09-22):

- **Specified**: The `head_repo` parameter MUST be included on `create_pull_request` and `push_to_pull_request_branch` fallback/review pull request creation API calls whenever `head-repo` differs from `target-repo`, including when both repositories share the same owner/organization. The owner-qualified `head` reference alone does not disambiguate the source repository in that case.
- **Updated**: Publication metadata to 1.29.5.

**Version 1.29.4** (2026-09-21):

- **Added**: Conformance verification requirements for systematic target authorization regression testing and fail-safe runtime assertions.
- **Updated**: Publication metadata to 1.29.4.

**Version 1.29.3** (2026-09-12):

- **Specified**: Runtime target authorization for `update_issue`, including wildcard-only resolution of agent-supplied temporary issue IDs.
- **Updated**: Publication metadata to 1.29.3.

**Version 1.29.2** (2026-09-12):

- **Specified**: Runtime target authorization for `remove_labels`, matching `add_labels`: omitted and explicit `triggering` targets are restricted to trusted event context, fixed numeric targets override agent output, and only wildcard targets may use agent-supplied item numbers.
- **Updated**: Publication metadata to 1.29.2.

**Version 1.29.1** (2026-09-12):

- **Specified**: Runtime target authorization for `add_labels`. Omitted and explicit `triggering` targets are restricted to trusted event context, fixed numeric targets override agent output, and only wildcard targets may use agent-supplied item numbers.
- **Updated**: Publication metadata to 1.29.1.

**Version 1.29.0** (2026-09-02):

- **Added**: `linear_create_issue`, `linear_add_comment`, and `linear_update_issue` Safe Output definitions.
- **Specified**: Fixed Linear GraphQL operations, variable-only dynamic values, API-key authentication, GraphQL error handling, target validation, standard content sanitization, staged execution, and credential isolation.
- **Specified**: Linear-only handlers do not request GitHub write permissions or use GitHub App installation tokens.
- **Updated**: Publication metadata to 1.29.0.

**Version 1.28.6** (2026-08-24):

- **Specified**: Pre-created pull request branches MUST be validated after creation and before downstream jobs treat them as trusted workflow state.
- **Specified**: Pre-created pull request validation MUST confirm the expected deterministic branch ref, valid pull request number, workflow-repository head, and workflow-repository base.
- **Specified**: Agent and safe-output checkouts in pre-created pull request mode MUST use the deterministic workflow-owned branch ref directly rather than activation-output-derived refs.
- **Updated**: Publication metadata to 1.28.6.

**Version 1.28.5** (2026-08-20):

- **Changed**: Default value of the `discussions` field on `hide-comment` inverted from `true` to `false`. The `discussions:write` permission is now opt-in, matching `add-comment`. Set `discussions: true` to hide comments on discussions; omitting the field no longer requests `discussions:write`.
- **Updated**: Section 7 `hide_comment` permission documentation, configuration examples, and notes to reflect the opt-in default.
- **Updated**: Publication metadata to 1.28.5.

**Version 1.28.4** (2026-08-15):

- **Added**: `approve_workflow_run` safe output definition, including its positive run-ID schema, fork-approval eligibility checks, triggering-PR authorization default, optional `allowed-pull-requests`, explicit credential requirement, and `actions: write` permission.
- **Specified**: Staged approval previews MUST not access GitHub or consume the handler max limit; live approvals are Abort operations for warn-mode threat-detection failures.
- **Updated**: Publication metadata to 1.28.4.

**Version 1.28.3** (2026-08-14):

- **Editorial-only**: Added the [safe-outputs scratchpad removal checklist](https://github.com/github/gh-aw/blob/main/specs/safe-outputs-scratchpad-removal.md) to track deletion of a deprecated scratchpad document by 2026-09-21; no normative requirements changed.
- **Updated**: Publication metadata to 1.28.3.

**Version 1.28.2** (2026-08-07):

- **Added**: Controlled `add_comment.comment_id` support for wildcard comment targets. Agent-supplied comment IDs MAY be accepted only when `safe-outputs.add-comment.target` is `"*"` and the exact positive integer ID appears in trusted `safe-outputs.add-comment.allows-comment-ids` workflow state.
- **Specified**: `allows-comment-ids` is REQUIRED before any agent-supplied `comment_id` is honored and accepts literal positive integer IDs, stringified positive integer IDs, or GitHub Actions expressions that resolve to such a list.
- **Updated**: Publication metadata to 1.28.2.

**Version 1.28.1** (2026-08-07):

- **Specified**: Normalized downstream safe-output payloads MUST include only `type` plus schema/config-declared fields, with undeclared agent-supplied fields stripped before handler or privileged-job consumption.
- **Removed**: Unconditional agent-controlled `add_comment.comment_id` from the default MCP input contract; status-comment reuse is limited to `target: "status"` with reusable comment IDs obtained from trusted workflow state.
- **Specified**: Optional advisory/enrichment fields marked `x-strip-on-error` MAY be omitted when invalid.
- **Specified**: Upload asset staging and publication MUST derive collision-resistant staged filenames and asset metadata from trusted staged files rather than agent-supplied metadata.
- **Specified**: Patch base metadata MUST be derived from the generated patch, and agent-supplied `diff_size` and base-commit metadata MUST NOT control privileged patch processing.
- **Updated**: Publication metadata to 1.28.1.

**Version 1.28.0** (2026-07-31):

- **Added**: GP5a specifying `safe-outputs.<type>.github-app` as a per-handler GitHub App override for safe output types.
- **Specified**: Type-specific GitHub App tokens MUST be minted with only the overridden handler's required permissions and MUST take precedence over shared safe-outputs credentials.
- **Specified**: Global `safe-outputs.github-app` permission aggregation excludes handlers that declare their own `github-app` override.
- **Specified**: Handlers with no effective `safe_outputs` GitHub API permission requirement MUST NOT mint a dedicated handler token and MUST fall back to existing token resolution.
- **Updated**: Safe output permission sections to reference the correct `github-app` field name.
- **Updated**: Publication metadata to 1.28.0.

**Version 1.27.0** (2026-07-29):

- **Removed**: `contents: read` from the required permissions of all output-only safe-output handlers. The permission was an unconditional baseline with no functional purpose in the `safe_outputs` job for handlers that only call issue, pull-request, discussion, checks, or security-events APIs. Operators who use tightly scoped GitHub Apps no longer need to justify a repository-contents read grant for pure output workloads.
- **Updated**: Permission tables for `create_issue`, `add_comment`, `close_issue`, `update_issue`, `assign_milestone`, `assign_to_user`, `unassign_from_user`, `assign_to_agent`, `link_sub_issue`, `set_issue_type`, `set_issue_field`, `comment_memory`, `create_discussion`, `update_discussion`, `close_discussion`, `hide_comment`, `add_labels`, `remove_labels`, `replace_label`, `add_reviewer`, `close_pull_request`, `mark_pull_request_as_ready_for_review`, `dismiss_pull_request_review`, `create_pull_request_review_comment`, `submit_pull_request_review`, `reply_to_pull_request_review_comment`, `resolve_pull_request_review_thread`, `update_pull_request` (without `update-branch`), `create_code_scanning_alert`, `autofix_code_scanning_alert`, `create_check_run`, `update_project`, `create_project`, and `create_project_status_update`.
- **Removed**: `upload_asset` PermissionBuilder — the `safe_outputs` job does not process `upload_asset` items (handled by the dedicated `publish_assets` job with `contents: write`); no permissions are contributed to `safe_outputs` for this handler.
- **Updated**: Publication metadata to 1.27.0.

**Version 1.26.0** (2026-07-16):

- **Added**: First-class fork-backed pull request semantics for `create_pull_request`, including distinct `target-repo` (upstream) and `head-repo` (automation-owned fork) roles.
- **Added**: `head-github-app` configuration for both `create_pull_request` and `push_to_pull_request_branch`, allowing a GitHub App to mint an ephemeral credential scoped to the fork/head repository at runtime. When `head-github-app` is configured, it takes precedence over `head-github-token`.
- **Specified**: Owner-qualified head references, dual-repository allowlist enforcement, least-privilege upstream/head credential roles, and required summary/manifest provenance fields (`upstream_repo`, `head_repo`, `base_sha`, `pushed_head_sha`, `credential_role`).
- **Specified**: `push_to_pull_request_branch` follow-up pushes remain limited to pull requests whose head repository exactly matches the configured `head-repo`; arbitrary contributor forks remain forbidden.
- **Updated**: Publication metadata to 1.26.0.

**Version 1.25.1** (2026-07-16):

- **Specified**: When `safe-outputs.github-app.repositories` is `["*"]`, implementations MUST omit the GitHub App installation-token `repositories` parameter rather than substituting `${{ github.event.repository.name }}`.
- **Clarified**: The wildcard repository behavior applies to activation-job token minting and to subsequent safe-output-job token minting, including `workflow_call` and other reusable-workflow scenarios.
- **Updated**: Publication metadata to 1.25.1.

**Version 1.25.0** (2026-07-15):

- **Added**: Replay authorization requirements in Section 10.6 for Agentic Maintenance `safe_outputs` replays in repositories using custom organization repository roles.
- **Specified**: Replay authorization MUST use exact `admin` or `maintain` standard roles and, for custom roles, the inherited standard-role metadata reported by GitHub rather than the custom role name or the collapsed legacy `permission` bucket.
- **Updated**: Publication metadata to 1.25.0.

**Version 1.24.0** (2026-06-13):

- **Changed**: Default value of the `discussions` field on `add-comment` inverted from `true` to `false`. The `discussions:write` permission is now opt-in. Set `discussions: true` to comment on discussions; omitting the field no longer requests `discussions:write`. The `hide-comment.discussions` default remains `true`.
- **Updated**: Section 7.3 `add_comment` permission documentation, configuration examples, and notes to reflect the opt-in default.
- **Updated**: Publication metadata to 1.24.0.

**Version 1.23.0** (2026-06-10):

- **Added**: `create_check_run` safe output type definition in Section 7.3, including full MCP tool schema, operational semantics, configuration parameters, and permission requirements.
- **Specified**: Dual-permission profile for `create_check_run`: `checks: write` when no `target` is configured; adds `pull-requests: read` when `target` is set (required for PR head SHA resolution via `GET /repos/{owner}/{repo}/pulls/{pull_number}`).
- **Specified**: SHA resolution order: API-fetched PR head SHA (when `target` configured) → event-payload `pull_request.head.sha` → `GITHUB_SHA` → `context.sha`.
- **Specified**: Staged-mode behavior: Pulls API call is skipped; preview message includes the resolved PR number when `target` is set.
- **Updated**: Publication metadata to 1.23.0.

**Version 1.22.0** (2026-06-06):

- **Added**: `base-branch` configuration parameter on `push_to_pull_request_branch`, matching the existing field on `create_pull_request`.
- **Added**: Normative base-branch resolution order for `push_to_pull_request_branch` (explicit config → runtime checkout manifest → `origin/HEAD` → repository default branch).
- **Added**: Hang-safety requirement for handler-issued git operations (`GIT_TERMINAL_PROMPT=0` plus enforced timeout) so credential-less execution contexts fail fast instead of blocking on prompts.
- **Updated**: Publication metadata to 1.22.0.

**Version 1.21.0** (2026-05-19):

- **Added**: `add_comment` status-comment reuse extension semantics in Section 7.1 for `target: "status"` behavior and issue/PR-only restrictions.
- **Added**: Changelog alignment subsection mapping safe-output/reviewer changelog items to this specification revision.
- **Updated**: Publication metadata to 1.21.0.
- **Clarified**: Section 10.5 now distinguishes real threat verdict annotations (`<!-- gh-aw-threat-detected -->`) from threat-engine tooling failures (`<!-- gh-aw-threat-engine-error -->`).

**Version 1.20.0** (2026-05-15):

- **Added**: Section 10.5 warn-mode threat-detection failure policy with mandatory reviewable annotation requirements (`agentic threat detected` caution, label, and XML marker).
- **Added**: Per-type policy matrix (Table WTD-A) annotating every safe output type as Reviewable, Convertible, or Abort during warn-mode threat failures.
- **Added**: Normative conversion fallback from `push_to_pull_request_branch` (`update-pull-request-branch`) to `create_pull_request`.
- **Added**: Compliance tests T-WTD-001 through T-WTD-003 for warn-mode threat-detection failure handling.
- **Updated**: Publication metadata to 1.20.0.

**Version 1.19.0** (2026-04-30):

- **Added**: Auto-injection of `create-issue` when no `safe-outputs:` section is present (or when only system types are configured). The injected config uses `max: 1`, with labels and `title-prefix` set to the workflow ID. Injection is suppressed when any non-builtin safe output is explicitly configured.
- **Updated**: Section 4.3 Configuration Propagation to document the implicit `create-issue` default path.
- **Updated**: Section 7.2 System Types to document `create-issue` conditional auto-injection.
- **Updated**: Publication metadata to 1.19.0

**Version 1.18.0** (2026-04-21):

- **Added**: `comment_memory` safe output type definition in Section 7.3, including file-based synchronization model and required permissions
- **Added**: Phase 8 "Comment Memory Round-Trip" in Section 4.2 defining end-to-end flow across GitHub comment, local files, agent, artifacts, threat detection, and comment upsert
- **Updated**: Publication metadata to 1.18.0

**Version 1.17.0** (2026-04-19):

- **Added**: `merge_pull_request` safe output type definition in Section 7.3, including schema, policy gate semantics, and required permissions
- **Documented**: Merge policy gates for checks, reviews, labels, branch constraints, file constraints, and base-branch restrictions
- **Updated**: Publication metadata to 1.17.0

**Version 1.15.0** (2026-03-29):

- **Added**: Section 11 "Cache Memory Integrity" specifying integrity-aware cache key format, git-backed branching, merge-down semantics, pre-agent setup, and post-agent commit requirements (CI1–CI12)
- **Added**: Threat T6 "Cache Integrity Poisoning" to Section 3.2, describing Bell-LaPadula write-up violations in cache-memory and their architectural mitigations
- **Added**: Terminology entries for *Integrity Level*, *Policy Hash*, *Integrity Branch*, and *Cache Poisoning*
- **Updated**: Table of Contents to include Section 11

**Version 1.14.0** (2026-02-22):

- **Added**: Section 5.5 "Templatable Fields" documenting support for GitHub Actions expressions in integer and boolean configuration fields
- **Updated**: GP1 (`footer` global), TS1 (`max`), and TS2 (`footer` type-specific) syntax to document expression support
- **Clarified**: Templatable integer fields (`max`) and templatable boolean fields (`footer`, `group`, `close-older-issues`, `hide-older-comments`, `close-older-discussions`, `draft`, `allow-empty`, `auto-merge`, `report-as-issue`, `unassign-first`) accept `${{ ... }}` GitHub Actions expressions in addition to literal values
- **Added**: Conformance requirements for runtime evaluation of templatable fields

**Version 1.13.0** (2026-02-18):

- **Added**: Optional `discussions` field for `add-comment` and `hide-comment` safe output types to control `discussions:write` permission
- **Enhanced**: Permission documentation for `add-comment` and `hide-comment` to explain conditional `discussions:write` inclusion
- **Added**: Configuration examples demonstrating `discussions: false` usage for GitHub Apps without Discussions permission
- **Fixed**: Issue where `add-comment` and `hide-comment` unconditionally requested `discussions:write` permission, causing 422 errors for GitHub Apps lacking Discussions permission
- **Default behavior**: `discussions: true` (or omitted) includes `discussions:write` for backward compatibility
- **Opt-out behavior**: `discussions: false` excludes `discussions:write` permission for GitHub Apps without Discussions permission

**Version 1.12.0** (2026-02-16):

- **Implemented**: MCE1 (Early Validation) for add_comment tool with MCP server constraint enforcement
- **Added**: Runtime validation in safe_outputs_handlers.cjs that enforces comment limits during tool invocation
- **Verified**: Dual enforcement pattern now operational - MCP server validates during Phase 4, safe output processor validates during Phase 6
- **Enhanced**: Error responses now use JSON-RPC error code -32602 with actionable messages containing specific constraint details
- **Tested**: Comprehensive test suite (16 test cases) validates E006/E007/E008 error handling and MCP error format compliance

**Version 1.11.0** (2026-02-15):

- **Added**: Section 8.3 "MCP Server Constraint Enforcement" specifying requirements for early validation during tool invocation (MCE1-MCE5)
- **Enhanced**: Tool descriptions to surface operational constraints to the LLM (e.g., add_comment mention/link/length limits)
- **Clarified**: Dual enforcement pattern requiring validation at both MCP server and safe output processor layers
- **Added**: Constraint consistency requirement (MCE5) ensuring limits are identical across tool schemas and enforcement code
- **Added**: Example constraint table for common safe output types with error codes
- **Updated**: add_comment tool description in safe_outputs_tools.json to include explicit constraint documentation

**Version 1.10.0** (2026-02-14):

- **Added**: `reply_to_pull_request_review_comment` safe output type definition (Section 7.3)
- **Updated**: Pattern 8 (Review Comment Workflow) to include reply-to-review-comment in example configuration

**Version 1.9.0** (2026-02-14):

- Added comprehensive validation pipeline ordering (7 stages)
- Added cross-repository security model with explicit allowlist rules
- Added content sanitization pipeline specification (5 stages)
- Added standardized error code catalog (E001-E010)
- Added edge case behavior specifications
- Added terminology section for consistency
- Enhanced security properties (SP6, SP7)
- Improved requirements testability

**Version 1.8.0** (2025-02-14):

- Initial W3C-style specification release
- Complete security model documentation
- Comprehensive safe output type catalog
- Protocol exchange pattern definitions
- Content security mechanisms
- Operational guarantees formalization

**Future Work**:

- Formal conformance test suite
- Extended threat modeling
- Performance benchmarks
- Additional safe output type proposals

---

## Sync Notes

This section maps normative specification requirements (§3–§11) to implementation files, enabling traceability between specification and code.

| Specification Section | Normative Requirements | Implementation File(s) |
|---|---|---|
| §3 Security Architecture | Privilege separation, threat mitigations (SP1–SP7), cross-repo rules | `pkg/workflow/safe_outputs_permissions.go`, `pkg/workflow/compiler_safe_outputs.go` |
| §3.1 Privilege Separation Model | Permission computation, `computePermissionsForSafeOutputs()` | `pkg/workflow/safe_outputs_permissions.go` |
| §3.2 Threat Model and Mitigations | Content sanitization, staged mode, permission scoping | `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_output_processor.cjs` |
| §4 Structural Components | MCP server configuration, data flow | `pkg/workflow/mcp_renderer_guard.go`, `pkg/workflow/mcp_github_config.go` |
| §4.2 Data Flow Sequence | Safe output processing phases (Phase 1–8) | `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_output_handler_manager.cjs` |
| §4.3 Configuration Propagation | Compiler-to-runtime config passing | `pkg/workflow/compiler_safe_outputs.go`, `pkg/workflow/compiler_safe_outputs_builder.go` |
| §5 Configuration Semantics | Frontmatter YAML parsing, type-specific config | `pkg/workflow/compiler_safe_outputs.go`, `pkg/workflow/safe_output_handlers.go` |
| §5.2 Global Parameters | `footer`, `staged`, `steer`, global max limits | `actions/setup/js/safe_outputs_config.cjs`, `pkg/workflow/compiler_safe_outputs.go`, `pkg/workflow/compiler_steering_issue.go` |
| §6 Universal Feature Interpretation | Max limit semantics (MR1–MR4), staged mode (SM1–SM4), footer attribution (FA1–FA11) | `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_outputs_mcp_server.cjs`, `actions/setup/js/messages_footer.cjs` |
| §7 Safe Output Type Definitions | Handler implementations for each type | `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_outputs_tools.json` |
| §7.0.3 Declared Field Payload Construction | Normalized payload construction, undeclared field stripping, `x-strip-on-error` advisory field handling | `actions/setup/js/collect_ndjson_output.cjs`, `actions/setup/js/safe_output_type_validator.cjs`, `pkg/workflow/safeoutputs/validation.go` |
| §7.1 Core Issue Operations | `create_issue`, `add_comment`, `hide_comment`, `close_issue` | `actions/setup/js/add_comment.cjs`, `actions/setup/js/safe_outputs_handlers.cjs` |
| §7.3 `push_to_pull_request_branch` and `upload_asset` | Append-only patch/bundle transport, versioned incremental bundle previews, merge-to-tree `git am` patches, size diagnostics, trusted patch metadata derivation, and upload asset staged-file metadata derivation | `actions/setup/js/generate_git_patch.cjs`, `actions/setup/js/git_patch_utils.cjs`, `actions/setup/js/push_to_pull_request_branch.cjs`, `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/upload_assets.cjs` |
| §8 Protocol Exchange Patterns | stdio container transport, tool invocation, MCP server constraint enforcement | `actions/setup/js/safe_outputs_mcp_server.cjs`, `actions/setup/js/safe_outputs_mcp_server_http.cjs` |
| §8.3 MCE1 Early Validation | Invocation-time validation wiring through MCP server startup | `actions/setup/js/safe_outputs_mcp_server.cjs` (`startSafeOutputsServer` → `createHandlers()`), `actions/setup/js/safe_outputs_handlers.cjs` (`addCommentHandler`, `createIssueHandler`, `updatePullRequestHandler`) |
| §8.3 MCE2 Tool Description Disclosure | Tool descriptions/schemas exposed during MCP tool registration | `actions/setup/js/safe_outputs_mcp_server.cjs` (`registerPredefinedTools` call), `actions/setup/js/safe_outputs_tools_loader.cjs` (`registerPredefinedTools`) |
| §8.3 MCE3 Actionable Error Responses | Structured MCP validation errors with remediation guidance | `actions/setup/js/safe_outputs_mcp_server.cjs` (`start()` call serving handler responses), `actions/setup/js/safe_outputs_handlers.cjs` (`buildIntentErrorResponse`, `addCommentHandler`) |
| §8.3 MCE4 Dual Enforcement | Invocation-time max checks before NDJSON append plus processor-time enforcement | `actions/setup/js/safe_outputs_mcp_server.cjs` (`createHandlers()` call path), `actions/setup/js/safe_outputs_handlers.cjs` (`enforcePerTypeMax`, `appendSafeOutputCounted`) |
| §8.3 MCE5 Constraint Configuration Consistency | Shared safe-outputs config passed into handler creation for consistent limits | `actions/setup/js/safe_outputs_mcp_server.cjs` (`bootstrapSafeOutputsServer`, `createHandlers(server, appendSafeOutput, safeOutputsConfig)`), `actions/setup/js/safe_outputs_handlers.cjs` (`getSafeOutputsToolConfig`) |
| §9 Content Integrity Mechanisms | Content sanitization pipeline | `actions/setup/js/safe_output_validator.cjs`, `actions/setup/js/safe_output_type_validator.cjs` |
| §10 Execution Guarantees | Idempotency, staged mode enforcement | `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_output_action_handler.cjs` |
| §10.7 Threat Detection Input Provenance | TDP1–TDP7 activation-sourced intent, deferred-value staging, fail-closed preparation, gated custom steps, metadata restoration, omitted activation | `pkg/workflow/threat_detection_job.go`, `pkg/workflow/threat_detection_steps.go`, `actions/setup/sh/prepare_detection_inputs.sh`, `actions/setup/sh/restore_detection_activation_metadata.sh`, `actions/setup/sh/prepare_threat_detection_files.sh` |
| §11 Cache Memory Integrity | Cache key format, integrity branches, git-backed branching | `pkg/workflow/compiler_safe_outputs.go`, `actions/setup/js/safe_outputs_bootstrap.cjs` |

Sync procedure:
1. Update this specification when changing safe output handlers, permission computation, or MCP server constraint logic.
2. Update corresponding implementation files in `actions/setup/js/`, `pkg/workflow/`, and `pkg/cli/` in the same change.
3. Re-run safe output tests to verify normative parity: `make test-safe-outputs`.

Sync follow-up tasks:

- Keep §7.0.2 and §8.3 mapping rows current when handler names or MCP wiring changes in `actions/setup/js/safe_outputs_handlers.cjs`, `actions/setup/js/safe_outputs_mcp_server.cjs`, or `actions/setup/js/safe_outputs_tools_loader.cjs`.

---

**End of Specification**

Copyright © 2025 GitHub, Inc. All rights reserved.

This document may be distributed and implemented according to the terms specified in the project license.
