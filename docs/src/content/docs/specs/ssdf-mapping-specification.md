---
title: SSDF Mapping Specification
spec: true
description: Normative mapping of NIST SP 800-218 SSDF v1.1 practices and tasks to GitHub Agentic Workflows features, with coverage classes and conformance tests
sidebar:
  order: 1390
---

# SSDF Mapping Specification

**Version**: 1.2.2\
**Status**: Working Draft\
**Publication Date**: 2026-12-21\
**Editor**: GitHub Agentic Workflows Team\
**This Version**: [ssdf-mapping-specification](/gh-aw/specs/ssdf-mapping-specification/)\
**Latest Published Version**: This document\
**Overview**: [Secure Software Development Framework (SSDF)](/gh-aw/reference/ssdf/)

---

## Abstract

This specification maps the practices and tasks of the NIST Secure Software Development Framework (SSDF) Version 1.1, published as NIST Special Publication 800-218, to features of GitHub Agentic Workflows (gh-aw). For each SSDF task it assigns a coverage class, identifies the gh-aw features that supply supporting controls or evidence, and states the residual responsibility that remains with the adopting organization. It defines conformance requirements for the mapping itself and for an *SSDF-aligned gh-aw deployment*, together with testable assertions.

## Status of This Document

This section describes the status of this document at the time of publication. This is a working draft and may be updated, replaced, or made obsolete at any time.

This document is informative with respect to NIST SP 800-218: it does not modify, interpret authoritatively, or replace the SSDF. It is normative only with respect to how this mapping is maintained and how a gh-aw deployment claims alignment with it. Using gh-aw does not by itself establish SSDF conformance or satisfy any attestation (for example, the CISA Secure Software Development Attestation Form).

Feature descriptions reflect behavior documented in the gh-aw reference documentation at the publication date. Where a feature description here diverges from its reference page, the reference page governs and this mapping MUST be corrected.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Terminology](#3-terminology)
4. [Mapping Model](#4-mapping-model)
5. [Prepare the Organization (PO)](#5-prepare-the-organization-po)
6. [Protect the Software (PS)](#6-protect-the-software-ps)
7. [Produce Well-Secured Software (PW)](#7-produce-well-secured-software-pw)
8. [Respond to Vulnerabilities (RV)](#8-respond-to-vulnerabilities-rv)
9. [SSDF-Aligned Deployment Profile](#9-ssdf-aligned-deployment-profile)
10. [Compliance Testing](#10-compliance-testing)
11. [Appendices](#appendices)
12. [References](#references)
13. [Change Log](#change-log)

---

## 1. Introduction

### 1.1 Purpose

Organizations that adopt agentic workflows in their software development life cycle (SDLC) need to show how autonomous AI agents fit within established secure development controls. The SSDF provides a common vocabulary for those controls. This specification:

1. Identifies which SSDF tasks gh-aw features support, and how.
2. Distinguishes controls that gh-aw enforces from controls it only makes observable, and from controls it does not address.
3. Defines a deployment profile whose settings an organization can cite as evidence when documenting SSDF alignment for agent-assisted development.

### 1.2 Scope

This specification covers:

- All 19 practices and 42 tasks of SSDF v1.1 (PO, PS, PW, RV groups).
- Two perspectives: gh-aw as a **toolchain used by a software producer** (the primary perspective), and gh-aw as a **mechanism that executes security tasks** (for example, agentic code review or vulnerability triage).
- gh-aw features available in compiled `.lock.yml` workflows, the `gh aw` CLI, and the runtime components (Agent Workflow Firewall, MCP Gateway, safe-output handlers, threat detection).

This specification does NOT cover:

- The internal secure development practices of the gh-aw project itself.
- GitHub platform controls (branch protection, rulesets, CODEOWNERS, secret scanning, Dependabot alerts, artifact attestations) except where a gh-aw feature integrates with them.
- Legal or contractual attestation requirements.
- SSDF revisions other than v1.1.

### 1.3 Design Goals

- **Traceability**: every SSDF task appears exactly once with an explicit coverage class.
- **Honesty**: a feature is listed only if it provides a concrete control or evidence; gaps are stated, not omitted.
- **Verifiability**: each `Enforced` mapping names a configuration whose effect can be observed in compiled output or run evidence.
- **Stability**: references use documentation pages rather than implementation file paths.

---

## 2. Conformance

### 2.1 Conformance Classes

This specification defines two conformance classes:

- **Conforming Mapping**: a version of this document (or a derived mapping) that satisfies all requirements in [Section 4](#4-mapping-model).
- **SSDF-Aligned gh-aw Deployment**: a repository or organization configuration of gh-aw that satisfies the requirements of [Section 9](#9-ssdf-aligned-deployment-profile) at a declared level.

### 2.2 Requirements Notation

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

Mapping tables and examples are informative unless a section states otherwise. Sections 4, 9 and 10 and Appendix B are normative.

### 2.3 Compliance Levels

An SSDF-Aligned gh-aw Deployment declares one level:

- **Level 1 (Baseline)**: compiler and runtime defaults are retained and not weakened.
- **Level 2 (Governed)**: Level 1 plus repository-wide policy, supply-chain verification, and review gates.
- **Level 3 (Evidenced)**: Level 2 plus retained telemetry, audit evidence, and external authorization of writes.

---

## 3. Terminology

**SSDF task**: an item identified as `<group>.<practice>.<task>` in SP 800-218 (for example, `PW.7.2`).

**Coverage class**: one of `Enforced`, `Supported`, `Evidence`, or `Organizational` as defined in [Section 4.2](#42-coverage-classes).

**Agentic change**: a modification to a repository, issue, pull request, or other GitHub object proposed by an AI agent and applied by a gh-aw safe-output handler.

**Lock file**: the compiled `.lock.yml` GitHub Actions workflow generated from a workflow markdown source.

**Agentic workflow SBOM**: a CycloneDX 1.7 software bill of materials describing declared toolchain dependencies from a compiled lock file, emitted by `gh aw compile --sbom` as `<workflow>.lock.cdx.json`. It is not an inventory of the product an agent develops.

**Operational BOM (OBOM)**: a run-specific native ACS AgBOM inventory emitted by a full single-run `gh aw audit` as `run.obom.agbom.json`, describing runtime inventory and usage, carrying UAS checkpoint integrity, and linking to the historical workflow SBOM when recoverable.

**Safe output**: a declared, validated write operation that a separate job performs on behalf of the read-only agent job. See [Safe Outputs](/gh-aw/reference/safe-outputs/).

**Adopting organization**: the software producer that uses gh-aw within its SDLC and claims SSDF alignment.

---

## 4. Mapping Model

### 4.1 Mapping Entry Structure

Each mapping entry MUST contain:

1. The SSDF task identifier and a short paraphrase of the task. Entries MUST NOT reproduce SSDF text beyond short identifying phrases.
2. Exactly one coverage class.
3. Zero or more gh-aw features, each linked to its reference documentation.
4. A residual responsibility statement whenever the class is not `Enforced`.

### 4.2 Coverage Classes

| Class | Meaning |
|---|---|
| `Enforced` | gh-aw applies a control by default or by declarative configuration, and violations fail compilation or block the run or write. |
| `Supported` | gh-aw provides a feature that the adopting organization can configure or operate to carry out the task, but does not require it. |
| `Evidence` | gh-aw produces records (logs, artifacts, traces, reports) that the adopting organization can use to demonstrate the task was performed. |
| `Organizational` | The task is primarily a process, policy, or people activity. gh-aw provides no material control; the organization MUST satisfy it independently. |

A mapping MUST assign the strongest class that is accurate for the default or documented configuration, where `Enforced` > `Supported` > `Evidence` > `Organizational`. A mapping MUST NOT assign `Enforced` to a control that can be disabled without a compile-time or runtime diagnostic.

### 4.3 Completeness and Uniqueness

A Conforming Mapping MUST contain exactly one entry for each of the 42 SSDF v1.1 tasks listed in [Appendix A](#appendix-a-ssdf-v11-task-inventory). Identifiers withdrawn or relocated in SSDF v1.1 (`PW.3.x`, `PW.4.3`) MUST NOT appear as entries.

### 4.4 Maintenance

When a gh-aw feature named in a mapping entry is renamed, removed, or changes default, the mapping MUST be updated in the same release that changes the feature. A change that lowers any entry's coverage class is a major-version change to this specification.

### 4.5 Gap Register

A Conforming Mapping MUST maintain a gap register ([Appendix B](#appendix-b-gap-register)). A *gap* is a part of an SSDF task's outcome that no gh-aw feature enforces, supports, or evidences.

1. Each gap MUST have a stable identifier `G-NNN` that is never reused, the affected SSDF task identifiers, a description, a status, and the version in which the status last changed.
2. Status MUST be one of `Open` (no gh-aw feature addresses it), `Partial` (a feature addresses part of it), `Out of scope` (deliberately left to the organization or the GitHub platform), or `Closed` (a feature now addresses it).
3. Every task classed `Organizational` MUST be referenced by at least one gap.
4. A gap MUST NOT be deleted. When a feature closes a gap, its status MUST become `Closed`, the closing feature MUST be named, and the affected mapping entries MUST be updated in the same change.
5. Adding, closing, or reclassifying a gap is a minor-version change; editorial changes to a gap description are patch changes.

---

## 5. Prepare the Organization (PO)

### 5.1 PO.1 — Define Security Requirements for Software Development

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PO.1.1 | Security requirements for development infrastructure | Supported | Repository policy in `.github/workflows/aw.json` (for example `"strict": true`); enterprise, organization, and repository defaults via [`gh aw env`](/gh-aw/reference/governance/); [runtime policy variables](/gh-aw/reference/environment-variables/) | Document infrastructure requirements and choose which gh-aw policies encode them. |
| PO.1.2 | Security requirements for the software being developed | Supported | Workflow frontmatter as declarative requirements for agent behavior: [`permissions`](/gh-aw/reference/permissions/), [`network`](/gh-aw/reference/network/), [`safe-outputs`](/gh-aw/reference/safe-outputs/), [`tools`](/gh-aw/reference/tools/) | Define product security requirements; gh-aw constrains agents, not product design. |
| PO.1.3 | Communicate requirements to third parties | Supported | Shared workflows and policy-only imports via [`imports`](/gh-aw/reference/imports/); [`source:` tracking](/gh-aw/reference/frontmatter/) for upstream-provided workflows | Contractual communication with suppliers. |

### 5.2 PO.2 — Implement Roles and Responsibilities

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PO.2.1 | Define and assign SDLC security roles | Supported | Trigger authorization with [`on.roles` and `on.bots`](/gh-aw/reference/triggers/) (default `[admin, maintainer, write]`); [manual approval gates](/gh-aw/reference/triggers/) bound to GitHub environments; [human review patterns](/gh-aw/reference/compliance-patterns/) | Define roles and assign people to them. |
| PO.2.2 | Role-based security training | Organizational | [AI transparency note](/gh-aw/introduction/ai-transparency/) and reference documentation MAY be used as training material | Provide and track training. |
| PO.2.3 | Management commitment to secure development | Organizational | — | Obtain and record management commitment. |

### 5.3 PO.3 — Implement Supporting Toolchains

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PO.3.1 | Specify tools and tool types required | Supported | Engine selection (`engine:`) with an optional compile-time engine allowlist (`GHAW_POLICY_ENGINES_ALLOWED`, see [compiler environment controls](/gh-aw/reference/compiler-enterprise-environment-controls/)), explicit [`tools`](/gh-aw/reference/tools/), [MCP servers via MCP Gateway](/gh-aw/reference/mcp-gateway/), pinned [AWF version](/gh-aw/reference/sandbox/) | Approve the list of permitted engines, models, and MCP servers, and set the compile environment that enforces the engine list; model and MCP server lists are not centrally enforced. |
| PO.3.2 | Securely deploy, operate, and maintain tools | Enforced | Actions pinned to commit SHAs with committed [`actions-lock.json`](/gh-aw/reference/compilation-process/); embedded compiler version checked against `.github/aw/compat.json` (`blockedVersions`, `minimumVersion`) per [Version Enforcement](/gh-aw/reference/releases/); `sandbox.agent.checksums-sha256` release integrity; [`gh aw upgrade`](/gh-aw/reference/releases/) | Keep the CLI and lock files current. |
| PO.3.3 | Configure tools to generate evidence artifacts | Evidence | Run artifacts (agent output, firewall audit logs, unified session) per [Artifacts](/gh-aw/reference/artifacts/); [CycloneDX workflow SBOMs](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories) (`gh aw compile --sbom`) and [audit operational BOMs](/gh-aw/reference/audit/#operational-inventories) (`gh aw audit`); [OpenTelemetry export](/gh-aw/reference/open-telemetry/); [`gh aw audit` and `gh aw logs`](/gh-aw/reference/audit/) | Configure retention and evidence storage. |

### 5.4 PO.4 — Define and Use Criteria for Software Security Checks

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PO.4.1 | Define criteria for security checks | Supported | [Threat detection](/gh-aw/reference/threat-detection/) custom prompts and custom steps; [`protected-files`](/gh-aw/reference/threat-detection/) policy; safe-output limits (`max`, `max-patch-size`, allowed labels and domains); [graders](/gh-aw/specs/graders-specification/) | Choose thresholds and acceptance criteria. |
| PO.4.2 | Gather and safeguard information supporting the criteria | Evidence | [`gh aw audit`](/gh-aw/reference/audit/) reports and finding codes; detection results in conclusion issues; [unified agent session](/gh-aw/specs/unified-agent-session-specification/) artifacts with secret redaction | Store and protect evidence for the required period. |

### 5.5 PO.5 — Implement and Maintain Secure Environments

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PO.5.1 | Separate and protect each development environment | Enforced | Agent job runs read-only with writes isolated to separate safe-output jobs ([architecture](/gh-aw/introduction/architecture/)); [Agent Workflow Firewall sandbox](/gh-aw/reference/sandbox/); [network allowlists](/gh-aw/reference/network/); [MCP Gateway](/gh-aw/reference/mcp-gateway/); [integrity filtering](/gh-aw/reference/integrity/) of untrusted GitHub content; strict mode rejecting unsafe `pull_request_target` role combinations | Protect runners and non-gh-aw environments. |
| PO.5.2 | Secure and harden endpoints | Supported | [Self-hosted runner](/gh-aw/reference/self-hosted-runners/) guidance; container memory limits and runtime profiles in [sandbox](/gh-aw/reference/sandbox/) | Harden developer endpoints and runner hosts. |

---

## 6. Protect the Software (PS)

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PS.1.1 | Store all code with least privilege and tamper protection | Enforced | Agent jobs receive minimal [`permissions`](/gh-aw/reference/permissions/); agent writes are mediated by [safe outputs](/gh-aw/reference/safe-outputs/); default [protected files](/gh-aw/reference/threat-detection/) guard manifests, CI configuration, and agent instruction files; [safe update](/gh-aw/specs/safe-update-specification/) review of new secrets, actions, and redirects; [frontmatter hash](/gh-aw/specs/frontmatter-hash-specification/) binding lock files to sources | Configure branch protection, rulesets, and CODEOWNERS. |
| PS.2.1 | Make release integrity verification information available | Supported | SHA-pinned actions and the `github/gh-aw-actions` repository ([compilation process](/gh-aw/reference/compilation-process/)); lock-bound [CycloneDX 1.7 workflow SBOMs](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories) (`gh aw compile --sbom`); AWF checksum manifests; AI attribution [footers](/gh-aw/reference/footers/) on agentic changes | Sign and attest the organization's own releases. |
| PS.3.1 | Archive and protect each release | Organizational | Lock files and `actions-lock.json` are committed with sources, so the workflow revision behind each agentic change is versioned | Archive released software. |
| PS.3.2 | Collect and share provenance for each release component | Evidence | Deterministic [CycloneDX 1.7 workflow SBOMs](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories) (`gh aw compile --sbom` emitting `<workflow>.lock.cdx.json` bound to lock SHA-256 and workflow body hash) and run-specific [ACS AgBOM operational BOMs](/gh-aw/reference/audit/#operational-inventories) (full single-run `gh aw audit` emitting `run.obom.agbom.json` from Unified Agent Session evidence and linked to the historical lock SBOM when recoverable); container image SBOMs via `--syft`; run-to-change linkage through footers and run IDs; [`source:` tracking](/gh-aw/reference/frontmatter/) and [`inlined-imports`](/gh-aw/reference/imports/) for workflow provenance; [Dependabot manifest generation](/gh-aw/reference/dependabot/) for workflow runtime dependencies | Retain and share toolchain inventories; generate product-release SBOMs and signed provenance or attestations separately. |

### 6.1 Agentic Inventory Evidence (Informative)

The workflow SBOM inventories declared actions, containers, runtimes, compiler,
engines, models, imports, skills, plugins, and MCP servers where lock metadata
is available. Generation is opt-in; default compilation does not create an
inventory. Existing companions are validated for stale bindings. `--syft`
generates container package SBOMs and `--grype` scans container vulnerabilities;
neither replaces the agentic workflow inventory.

Full single-run audits emit an OBOM, including on cached-report reuse. Job- and
step-only audits do not provide full-run inventories. Audit observations can
include engine versions, container digests, inference endpoints, model aliases,
and execution-environment details. Declared dependencies are not promoted to
observed dependencies merely because they occur in a lock file.

Historical recovery uses the exact executed workflow lock, not the current
checkout or current compiler defaults. Missing or stale historical SBOMs are
regenerated from that lock. Unavailable execution provenance or historical
artifacts remain explicit limitations rather than a link to a substitute
revision. Both inventory types mark unresolved dependencies and incomplete
evidence; runner telemetry is unverified, not cryptographic attestation.
Agentic inventories support the mapped tasks without establishing complete
product-release provenance or changing their coverage classes.

---

## 7. Produce Well-Secured Software (PW)

### 7.1 PW.1 and PW.2 — Design and Design Review

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PW.1.1 | Assess risk through threat modeling | Supported | Agentic workflows MAY perform design and threat analysis and publish findings with `create-issue` or `create-discussion`; gh-aw's own [security architecture specification](https://github.com/github/gh-aw/blob/main/specs/security-architecture-spec.md) models agent threats | Own and approve the threat model. |
| PW.1.2 | Track and maintain design requirements and risk decisions | Evidence | Safe outputs record decisions as issues and discussions; [human review patterns](/gh-aw/reference/compliance-patterns/) link proposal, assignment, and pull request | Decide and record risk acceptance. |
| PW.1.3 | Use standardized security features | Supported | Reusable, centrally maintained security controls (safe outputs, threat detection, firewall) through [`imports`](/gh-aw/reference/imports/) | Select organization-standard security services. |
| PW.2.1 | Review the design against requirements and risk | Supported | Agentic design review workflows; [`safe-outputs.authorization`](/gh-aw/reference/governance/) to require an external authority before writes | Ensure qualified human design review. |

### 7.2 PW.4 — Reuse Existing, Well-Secured Software

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PW.4.1 | Acquire and maintain well-secured components | Supported | [APM dependencies](/gh-aw/reference/dependencies/) for agent packages; [Dependabot manifests](/gh-aw/reference/dependabot/); [CycloneDX workflow inventories](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories) (`gh aw compile --sbom`) and container image scanners (`--syft`, `--grype`); `protected-files` requires review of agent edits to dependency manifests | Select and vet components. |
| PW.4.2 | Create and maintain in-house components | Supported | Shared workflow components via [`imports`](/gh-aw/reference/imports/) and [sharing workflows](/gh-aw/guides/sharing-workflows/); `gh aw update` refreshes sourced workflows | Govern internal component ownership. |
| PW.4.4 | Verify acquired components remain conformant | Enforced | Compile-time action SHA pinning; `compat.json` version revocation; AWF checksum verification; stale-binding validation for existing `.lock.cdx.json` [CycloneDX workflow inventories](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories); [safe update](/gh-aw/specs/safe-update-specification/) diffs of action and secret changes | Monitor product dependencies. |

### 7.3 PW.5 and PW.6 — Secure Coding and Build Configuration

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PW.5.1 | Follow secure coding practices | Supported | Workflow prompts, [skills](/gh-aw/reference/frontmatter/), and custom agents MAY encode secure coding rules for coding agents; threat detection reviews generated patches before they are applied | Define secure coding standards. |
| PW.6.1 | Use compiler and build tools that improve security | Enforced | `gh aw compile` with strict mode (default `true`) and built-in [Actions/AW lint rules](/gh-aw/reference/workflow-linters/); optional `--actionlint`, `--zizmor`, `--poutine`, `--runner-guard` scanners ([CLI](/gh-aw/setup/cli/)) | Configure product build tooling. |
| PW.6.2 | Determine and enforce compiler and build settings | Enforced | `"strict": true` in `aw.json` prevents opt-out; workflows compiled with `strict: false` cannot run on public repositories; compile-time defaults via `GH_AW_DEFAULT_*` ([governance](/gh-aw/reference/governance/)) | Choose and document settings for product builds. |

### 7.4 PW.7 and PW.8 — Code Review and Testing

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PW.7.1 | Decide whether to use code review or analysis | Supported | Agentic review workflows using `create-pull-request-review-comment` and `submit-pull-request-review` ([pull request safe outputs](/gh-aw/reference/safe-outputs-pull-requests/)) | Decide review policy. |
| PW.7.2 | Perform code review and analysis; record results | Enforced | Every agentic patch passes [threat detection](/gh-aw/reference/threat-detection/) before safe outputs apply it (default warning mode aborts non-reviewable outputs, converts branch pushes into review PRs, and annotates reviewable outputs; `continue-on-error: false` blocks all safe outputs); protected-file changes on `create-pull-request` default to `request-review` (submitting a `REQUEST_CHANGES` review) and on `merge-pull-request` default to `blocked`; review results are recorded on the pull request | Require independent human approval before merge through branch protection or rulesets. |
| PW.8.1 | Decide whether executable code testing is needed | Organizational | — | Decide testing policy. |
| PW.8.2 | Scope, design, and perform tests; record results | Supported | Agents MAY run tests in the sandbox; pull requests created by safe outputs can [trigger CI](/gh-aw/reference/triggering-ci/); [staged mode](/gh-aw/reference/staged-mode/) previews writes | Define test coverage and gate merges on CI. |

### 7.5 PW.9 — Secure Defaults

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| PW.9.1 | Define a secure baseline configuration | Enforced | Secure-by-default compilation: read-only agent permissions, network firewall enabled, strict mode on, threat detection on, protected files on, trigger roles limited to `[admin, maintainer, write]` | Define product defaults. |
| PW.9.2 | Implement and document the default configuration | Supported | [Frontmatter reference](/gh-aw/reference/frontmatter/) documents defaults; [safe rollout guide](/gh-aw/guides/safe-rollout/) progresses from staged to production writes | Document product defaults for customers. |

---

## 8. Respond to Vulnerabilities (RV)

| Task | Summary | Class | gh-aw features | Residual responsibility |
|---|---|---|---|---|
| RV.1.1 | Gather vulnerability information continuously | Supported | Scheduled agentic triage using GitHub tools to read security alerts; experimental `code-scanning-alert` and `dependabot-alerts` [gateway triggers](/gh-aw/reference/webhook-triggers/) | Subscribe to vulnerability sources. |
| RV.1.2 | Review, analyze, and test code to find vulnerabilities | Supported | Agentic security review workflows that emit [`create-code-scanning-alert`](/gh-aw/reference/safe-outputs/) findings | Define review cadence. |
| RV.1.3 | Have a vulnerability disclosure and response policy | Supported | [`create-security-advisory`](/gh-aw/reference/safe-outputs/) and `add-security-advisory-comment` safe outputs for drafting advisories | Publish and operate the disclosure policy. |
| RV.2.1 | Analyze each vulnerability to plan remediation | Supported | Agentic triage that classifies alerts and records analysis in issues | Approve risk ratings. |
| RV.2.2 | Plan and implement risk responses | Supported | [`autofix-code-scanning-alert`](/gh-aw/reference/safe-outputs/) and `create-pull-request` for fixes, gated by threat detection and protected files | Approve and release fixes. |
| RV.3.1 | Analyze root causes | Supported | Agentic root-cause analysis; [`gh aw audit`](/gh-aw/reference/audit/) for failures in agentic workflows themselves | Own root-cause conclusions. |
| RV.3.2 | Analyze root causes over time to find patterns | Evidence | `gh aw logs` cross-run reports and cluster analysis; [OpenTelemetry](/gh-aw/reference/open-telemetry/) traces | Run periodic trend reviews. |
| RV.3.3 | Proactively find and fix similar vulnerabilities | Supported | Agentic variant analysis across repositories using [cross-repository](/gh-aw/reference/cross-repository/) safe outputs | Authorize multi-repository remediation. |
| RV.3.4 | Update the SDLC to prevent recurrence | Supported | Centralized policy updates propagate through shared imports, `gh aw env` defaults, and `compat.json` revocation | Change the SDLC process. |

---

## 9. SSDF-Aligned Deployment Profile

This section is normative.

### 9.1 Level 1 (Baseline)

A Level 1 deployment:

1. MUST compile all agentic workflows with strict mode enabled and MUST NOT set `strict: false`.
2. MUST commit generated `.lock.yml` files and `.github/aw/actions-lock.json`.
3. MUST NOT disable threat detection for any workflow that declares a write-capable safe output.
4. MUST NOT set `protected-files: allowed` on `create-pull-request` or `push-to-pull-request-branch`.
5. MUST NOT disable the agent firewall.
6. MUST NOT grant the agent job write permissions other than those the compiler adds for supported features.
7. MUST NOT set `on.roles: all` on workflows triggered by `pull_request_target`.

### 9.2 Level 2 (Governed)

A Level 2 deployment MUST satisfy Level 1 and:

1. MUST set `"strict": true` in `.github/workflows/aw.json`.
2. MUST run `gh aw compile` with `--actionlint`, `--zizmor`, and `--poutine` in continuous integration, and MUST treat new error-severity findings as blocking.
3. MUST require human approval for pull requests created by agentic workflows through branch protection or rulesets.
4. SHOULD manage engine, model, and budget defaults through `gh aw env` at organization or enterprise scope.
5. SHOULD use `tools.github.min-integrity` at a level other than `none` for workflows that read untrusted content.
6. SHOULD import shared security policy from a centrally owned workflow.
7. SHOULD generate and commit CycloneDX workflow inventories (`gh aw compile --sbom`) so lock files have hash-bound `.lock.cdx.json` companions.

### 9.3 Level 3 (Evidenced)

A Level 3 deployment MUST satisfy Level 2 and:

1. MUST export OpenTelemetry traces or retain run artifacts for at least the organization's evidence retention period.
2. MUST configure `safe-outputs.authorization` for workflows that perform repository writes.
3. MUST review `gh aw audit` (including run-specific `run.obom.agbom.json` operational inventories) or `gh aw logs` reports at a documented interval.
4. SHOULD use `manual-approval` environments for workflows that write to production-relevant targets.

### 9.4 Claims

An organization claiming alignment MUST state the level, the repositories in scope, every entry in Sections 5–8 classed `Organizational` together with how it is satisfied, and how it addresses each gap in Appendix B with status `Open` or `Partial`. A claim MUST NOT describe an `Evidence` or `Supported` entry as enforced by gh-aw.

---

## 10. Compliance Testing

### 10.1 Mapping Tests

- **T-SSDF-001**: Every SSDF v1.1 task in Appendix A has exactly one mapping entry. Expected: 42 entries, no duplicates.
- **T-SSDF-002**: No entry uses a withdrawn identifier (`PW.3.x`, `PW.4.3`). Expected: none present.
- **T-SSDF-003**: Every entry has exactly one coverage class from Section 4.2.
- **T-SSDF-004**: Every non-`Enforced` entry has a residual responsibility statement.
- **T-SSDF-005**: Every linked gh-aw documentation page resolves during the documentation build.
- **T-SSDF-006**: For each `Enforced` entry, disabling the named control produces a compile error, compile warning, runtime failure, or blocked write.
- **T-SSDF-007**: Every gap in Appendix B has a unique `G-NNN` identifier, at least one valid SSDF task, a status from Section 4.5, and a version. Every `Closed` gap names its closing feature.
- **T-SSDF-008**: Every `Organizational` task appears in at least one gap. Expected: PO.2.2, PO.2.3, PS.3.1, PW.8.1 are referenced.
- **T-SSDF-009**: No gap identifier present in a previous version is missing from the current version.

### 10.2 Deployment Tests

- **T-SSDF-101**: `gh aw compile --strict` succeeds for all workflows in scope (Level 1).
- **T-SSDF-102**: No workflow source contains `strict: false`, `protected-files: allowed`, or a disabled firewall (Level 1).
- **T-SSDF-103**: `git status` is clean after `gh aw compile`, confirming lock files and `actions-lock.json` are committed (Level 1).
- **T-SSDF-104**: Every `uses:` reference in each lock file is pinned to a full commit SHA, except documented stable-tag fallbacks (Level 1).
- **T-SSDF-201**: `.github/workflows/aw.json` contains `"strict": true` (Level 2).
- **T-SSDF-202**: CI runs `gh aw compile --actionlint --zizmor --poutine` and fails on error-severity findings (Level 2).
- **T-SSDF-203**: A ruleset requires at least one approving review on the default branch (Level 2).
- **T-SSDF-204**: If the Level 2 workflow-inventory recommendation is adopted, each workflow in scope has a committed `.lock.cdx.json` companion generated by `gh aw compile --sbom`. Validate its binding to the committed lock file and workflow source; recompilation with unchanged inputs leaves the companion unchanged (Level 2, conditional).
- **T-SSDF-301**: Each writing workflow declares `safe-outputs.authorization` or inherits it from `aw.json` (Level 3).
- **T-SSDF-302**: Telemetry or artifacts for a sampled run are retrievable after the retention period begins (Level 3).
- **T-SSDF-303**: If full single-run audits are used for Level 3 evidence review, a sampled `gh aw audit RUN_ID` produces `run.obom.agbom.json`, including on cached-report reuse. Check that declarations, availability, and usage are distinct, that valid UAS checkpoint and historical SBOM bindings are recorded when available, and that unavailable evidence is explicitly incomplete rather than replaced with current-checkout data (Level 3, conditional).

### 10.3 Compliance Checklist

| Requirement | Test ID | Level | Status |
|---|---|---|---|
| Complete, unique task coverage | T-SSDF-001, T-SSDF-002 | Mapping | Required |
| Valid classes and residuals | T-SSDF-003, T-SSDF-004 | Mapping | Required |
| Resolvable references | T-SSDF-005 | Mapping | Required |
| Enforced controls are enforceable | T-SSDF-006 | Mapping | Required |
| Gap register is complete and append-only | T-SSDF-007 – T-SSDF-009 | Mapping | Required |
| Strict compilation and committed lock files | T-SSDF-101 – T-SSDF-104 | 1 | Required |
| Repository-wide strict mode and scanners | T-SSDF-201, T-SSDF-202 | 2 | Required |
| Human review of agentic pull requests | T-SSDF-203 | 2 | Required |
| Lock-bound workflow SBOMs, when adopted | T-SSDF-204 | 2 | Conditional |
| External authorization and evidence retention | T-SSDF-301, T-SSDF-302 | 3 | Required |
| Run-specific OBOM evidence, when full audits are used | T-SSDF-303 | 3 | Conditional |

---

## Appendices

### Appendix A: SSDF v1.1 Task Inventory

| Group | Practice | Tasks |
|---|---|---|
| PO | PO.1 Define security requirements | PO.1.1, PO.1.2, PO.1.3 |
| PO | PO.2 Implement roles and responsibilities | PO.2.1, PO.2.2, PO.2.3 |
| PO | PO.3 Implement supporting toolchains | PO.3.1, PO.3.2, PO.3.3 |
| PO | PO.4 Define and use criteria for security checks | PO.4.1, PO.4.2 |
| PO | PO.5 Implement and maintain secure environments | PO.5.1, PO.5.2 |
| PS | PS.1 Protect all forms of code | PS.1.1 |
| PS | PS.2 Provide release integrity verification | PS.2.1 |
| PS | PS.3 Archive and protect each release | PS.3.1, PS.3.2 |
| PW | PW.1 Design to meet security requirements | PW.1.1, PW.1.2, PW.1.3 |
| PW | PW.2 Review the design | PW.2.1 |
| PW | PW.4 Reuse well-secured software | PW.4.1, PW.4.2, PW.4.4 |
| PW | PW.5 Adhere to secure coding practices | PW.5.1 |
| PW | PW.6 Configure build processes | PW.6.1, PW.6.2 |
| PW | PW.7 Review and analyze human-readable code | PW.7.1, PW.7.2 |
| PW | PW.8 Test executable code | PW.8.1, PW.8.2 |
| PW | PW.9 Secure settings by default | PW.9.1, PW.9.2 |
| RV | RV.1 Identify and confirm vulnerabilities | RV.1.1, RV.1.2, RV.1.3 |
| RV | RV.2 Assess, prioritize, and remediate | RV.2.1, RV.2.2 |
| RV | RV.3 Analyze root causes | RV.3.1, RV.3.2, RV.3.3, RV.3.4 |

Total: 19 practices, 42 tasks.

### Appendix B: Gap Register

This appendix is normative. It is maintained according to [Section 4.5](#45-gap-register).

| ID | SSDF tasks | Gap | Status | Since |
|---|---|---|---|---|
| G-001 | PS.2.1, PS.3.2 | gh-aw does not generate signed provenance or artifact attestations for compiled lock files or for agentic changes. Integrity relies on SHA pinning, checksums, and repository history. | Open | 1.1.0 |
| G-002 | PS.3.2, PW.4.1 | Agentic inventory generation is supported: `gh aw compile --sbom` emits lock-bound CycloneDX 1.7 workflow SBOMs and full single-run `gh aw audit` emits run OBOMs linked to historical workflow SBOMs when recoverable. Remaining gaps are opt-in workflow SBOM generation; unresolved transitive action/script dependencies, recursive imports, container packages (unless separately scanned with `--syft`), and dynamic expressions; unavailable historical or runtime evidence; unverified runner telemetry; and organization-owned product-release SBOMs. See [Section 6.1](#61-agentic-inventory-evidence-informative). | Partial | 1.2.0 |
| G-003 | PW.8.2 | Safe outputs do not require tests to pass before creating or pushing a change; merge gating depends on CI and rulesets configured outside gh-aw. | Partial | 1.1.0 |
| G-004 | PW.7.2 | Threat detection is model-based and not deterministic; in default warning mode (`continue-on-error: true`) reviewable outputs are annotated rather than blocked, and `request-review` on protected-file changes submits a `REQUEST_CHANGES` review without preventing merge unless branch protection or rulesets require approval. | Partial | 1.1.0 |
| G-005 | PO.3.1, PO.1.1 | A compile-time engine allowlist is available: when `GHAW_POLICY_ENGINES_ALLOWED` is set in the compile environment, a workflow whose resolved engine is not listed fails compilation, and a malformed value fails closed. Remaining gaps: it is an environment setting of the compiling process, so it protects only compilations that run with it and is not repository-committed or tamper-evident; there is no equivalent allowlist for MCP servers; model allow and block policy is experimental and applies only to AWF configuration; defaults via `gh aw env` set values but do not prohibit overrides; and runtime policy variables cover only strict-mode and pull request creation. | Partial | 1.2.2 |
| G-006 | PO.3.3, PO.4.2 | Run evidence is stored as Actions artifacts subject to configurable retention (`artifact_retention_days`) without tamper-evident or long-term storage. OpenTelemetry export moves evidence to an organization-operated backend. | Partial | 1.1.0 |
| G-007 | PO.1.3 | No machine-readable format communicates security requirements to third parties beyond shared workflow imports. | Open | 1.1.0 |
| G-008 | PO.5.2 | gh-aw does not verify the hardening of self-hosted runner hosts or developer endpoints. | Out of scope | 1.1.0 |
| G-009 | PO.2.2, PO.2.3 | Security training and management commitment are not represented in gh-aw. | Out of scope | 1.1.0 |
| G-010 | PS.3.1 | gh-aw does not archive released software; only workflow sources and lock files are versioned. | Out of scope | 1.1.0 |
| G-011 | PW.8.1 | Deciding whether executable testing is needed is a policy decision with no gh-aw control. | Out of scope | 1.1.0 |
| G-012 | RV.1.3 | gh-aw can draft security advisories but does not publish or operate a vulnerability disclosure policy. | Partial | 1.1.0 |

### Appendix C: Coverage Summary (Informative)

| Class | Count | Tasks |
|---|---|---|
| Enforced | 8 | PO.3.2, PO.5.1, PS.1.1, PW.4.4, PW.6.1, PW.6.2, PW.7.2, PW.9.1 |
| Supported | 25 | PO.1.1, PO.1.2, PO.1.3, PO.2.1, PO.3.1, PO.4.1, PO.5.2, PS.2.1, PW.1.1, PW.1.3, PW.2.1, PW.4.1, PW.4.2, PW.5.1, PW.7.1, PW.8.2, PW.9.2, RV.1.1, RV.1.2, RV.1.3, RV.2.1, RV.2.2, RV.3.1, RV.3.3, RV.3.4 |
| Evidence | 5 | PO.3.3, PO.4.2, PS.3.2, PW.1.2, RV.3.2 |
| Organizational | 4 | PO.2.2, PO.2.3, PS.3.1, PW.8.1 |

### Appendix D: Example Level 2 Workflow (Informative)

```aw
---
on:
  pull_request:
    types: [opened, synchronize]
permissions:
  contents: read
  pull-requests: read
tools:
  github:
    min-integrity: approved
safe-outputs:
  create-pull-request-review-comment:
    max: 10
  submit-pull-request-review:
    max: 1
---

# Security Review

Review the changed files for injection, authorization, and secret-handling
defects. Report each finding as a review comment with a remediation.
```

```json title=".github/workflows/aw.json"
{ "strict": true }
```

```bash
gh aw compile --sbom --actionlint --zizmor --poutine
```

### Appendix E: Security Considerations

- An agentic workflow that performs an SSDF task (for example, code review) is itself part of the SDLC toolchain and is in scope of PO.3 and PO.5.
- `Supported` and `Evidence` entries depend on correct organizational configuration; misconfiguration can produce evidence without the intended control.
- AI-generated review and triage are not substitutes for accountable human decisions where SSDF tasks or organizational policy require them.
- Attribution of an agentic change to a publishing identity is not evidence of human review. See [Human Review and Compliance Patterns](/gh-aw/reference/compliance-patterns/).
- Artifacts and telemetry can contain sensitive repository content; retention and access MUST follow the organization's data-handling policy.

---

## References

### Normative References

- **[RFC 2119]** S. Bradner. [Key words for use in RFCs to Indicate Requirement Levels](https://www.ietf.org/rfc/rfc2119.txt). IETF, March 1997.
- **[SP 800-218]** M. Souppaya, K. Scarfone, D. Dodson. [Secure Software Development Framework (SSDF) Version 1.1: Recommendations for Mitigating the Risk of Software Vulnerabilities](https://csrc.nist.gov/pubs/sp/800/218/final). NIST, February 2022.

### Informative References

- [GitHub Agentic Workflows Security Architecture Specification](https://github.com/github/gh-aw/blob/main/specs/security-architecture-spec.md)
- [Safe Outputs Specification](/gh-aw/specs/safe-outputs-specification/)
- [Safe Update Specification](/gh-aw/specs/safe-update-specification/)
- [Frontmatter Hash Specification](/gh-aw/specs/frontmatter-hash-specification/)
- [Unified Agent Session Specification](/gh-aw/specs/unified-agent-session-specification/)
- [CycloneDX Workflow Inventories](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories)
- [Operational Inventories](/gh-aw/reference/audit/#operational-inventories)
- [Threat Detection](/gh-aw/reference/threat-detection/)
- [Configuration Governance](/gh-aw/reference/governance/)

---

## Change Log

### Version 1.2.2 (Working Draft)

- **Added**: Compile-time engine allowlist `GHAW_POLICY_ENGINES_ALLOWED`, referenced from `PO.3.1`; a non-listed engine fails compilation and a malformed value fails closed.
- **Clarified**: Remaining `G-005` limitations. The gap remains `Partial`, and coverage classes are unchanged (`PO.3.1` stays `Supported` because the control depends on the compile environment).

### Version 1.2.1 (Working Draft)

- **Clarified**: Agentic workflow SBOM and audit OBOM scope, declared versus observed dependencies, historical recovery, and remaining `G-002` limitations. Coverage classes and gap statuses are unchanged.
- **Added**: Conditional evidence checks `T-SSDF-204` and `T-SSDF-303` for deployments that adopt workflow SBOMs or full single-run audits.

### Version 1.2.0 (Working Draft)

- **Changed**: Updated `PO.3.3`, `PS.2.1`, `PS.3.2`, `PW.4.1`, `PW.4.4`, and Section 9 for lock-bound CycloneDX 1.7 workflow SBOMs (`gh aw compile --sbom`) and run-specific operational BOMs (`gh aw audit` `.obom.cdx.json`).
- **Changed**: Reclassified gap `G-002` from `Open` to `Partial` to reflect CycloneDX workflow SBOM and audit OBOM support alongside remaining completeness and attestation limitations.

### Version 1.1.0 (Working Draft)

- **Added**: Gap register (Section 4.5, Appendix B) with gaps G-001 – G-012.
- **Added**: Gap register tests T-SSDF-007 – T-SSDF-009.
- **Changed**: Renumbered appendices C–E.

### Version 1.0.0 (Working Draft)

- **Added**: Initial mapping of all 42 SSDF v1.1 tasks to gh-aw features with coverage classes.
- **Added**: Three-level SSDF-aligned deployment profile.
- **Added**: Mapping and deployment compliance tests (T-SSDF-001 – T-SSDF-302).

---

*Copyright © 2026 GitHub, Inc. All rights reserved.*
