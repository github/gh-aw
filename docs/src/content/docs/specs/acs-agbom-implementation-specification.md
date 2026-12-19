---
title: ACS AgBOM Implementation Specification
spec: true
description: Draft GH-AW profile for exporting and consuming audited run inventories in native OWASP ACS Inspect AgBOM format.
sidebar:
  order: 1372
version: "0.2.0"
status: Draft
publication_date: "2026-12-06"
editors:
  - name: GitHub Agentic Workflows Team
    organization: GitHub
---

# ACS AgBOM Implementation Specification

**Version**: 0.2.0<br>
**Status**: Working Draft<br>
**Draft date**: 2026-12-06<br>
**Editors**: GitHub Agentic Workflows Team (GitHub)<br>
**Latest version**: This document

## Abstract

This specification defines the GitHub Agentic Workflows (GH-AW) profile for exporting an audited run's operational bill of materials as an OWASP Agent Control Standard (ACS) Inspect Agent Bill of Materials (AgBOM). It defines which evidence enters the graph, how the export references a finalized Unified Agent Session (UAS) and a historical software bill of materials (SBOM), and how consumers distinguish document integrity, inventory identity, and evidence completeness.

## Status of This Document

This is a GH-AW working draft based on the [native AgBOM migration (#84935)](https://github.com/github/gh-aw/pull/84935) and [UAS checkpoint implementation (#84858)](https://github.com/github/gh-aw/pull/84858). GH-AW maintainers review changes in the project repository. This document may change or be superseded. It is not a W3C or OWASP publication, endorsement, or conformance certification.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Artifacts and evidence](#3-artifacts-and-evidence)
4. [Execution provenance and SBOM binding](#4-execution-provenance-and-sbom-binding)
5. [Component graph and collection](#5-component-graph-and-collection)
6. [Document and inventory digests](#6-document-and-inventory-digests)
7. [Privacy and failure handling](#7-privacy-and-failure-handling)
8. [Compliance testing](#8-compliance-testing)
9. [References](#9-references)
10. [Appendices](#10-appendices)
11. [Change log](#11-change-log)

## 1. Introduction

*Informative.*

The AgBOM inventories runtime capabilities and their use without presenting the execution transcript as inventory. It distinguishes what was declared, what was available, and what was recorded as used. For example, a gateway tool can appear in inventory even when no call to that tool occurred.

The profile uses the ACS v0.1.0 **document format**, not the ACS protocol. It does not implement a Guardian, ACS JSON-RPC handshakes or hooks, `agbom/snapshot`, `agbom/changed`, or a SessionContext audit chain. It does not claim ACS-Inspect, ACS-Inspect-Dynamic, ACS-Provenance, ACS-Audit, ACS-Crypto, or full ACS conformance. It does not implement a CAO importer or external checkpoint publication. CAO and other downstream consumers can use the same artifact contract.

## 2. Conformance

*Normative.*

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

| Class | Conformance requirement |
| --- | --- |
| **Producer** | Meets all applicable producer requirements in §§3–7 when exporting an audited run. |
| **Consumer** | Meets all applicable consumer requirements in §§3–7 when accepting a document as GH-AW profile output or using its evidence claims. |

This profile has no tiered compliance levels. Partial evidence is an expected output of a conforming producer, not partial conformance. The profile version (`0.1.0`), native `agbom_version` (`"0.1.0"`), UAS checkpoint `version` (`1`), and GH-AW `projection_version` (`1`) are independent.

## 3. Artifacts and evidence

*Normative.*

### 3.1 Operational artifact

A producer MUST write `run.obom.agbom.json` in the audit output directory for a successful full-run export, including when reusing a cached audit report. It MUST NOT make a full-run export for a job-scoped, step-scoped, or grouped audit. The document MUST be native ACS AgBOM JSON with `agbom_version: "0.1.0"`, `agent`, `components`, UTC `generated_at`, `agbom_hash`, and the top-level `x-gh-aw` extension defined below. The producer MUST validate against the pinned document, component, and provenance schemas offline, with format assertions enabled, before publishing the AgBOM atomically.

A consumer MUST check the version and native schema and require the profile's `generated_at`, `agbom_hash`, and `x-gh-aw` fields before accepting a document as profile output. It MUST NOT accept a legacy CycloneDX operational inventory or fall back to a CycloneDX OBOM reader. CycloneDX 1.7 remains the format for the separate software SBOM; it is not an alternate operational serialization in this profile. `gh aw compile --sbom` continues to emit the deterministic `<workflow>.lock.cdx.json` beside the compiled lock; this profile does not change that compilation path.

### 3.2 Finalized UAS checkpoint

The producer MUST select `usage/aw_session.jsonl` in preference to `aw_session.jsonl` in the audit directory. It MUST use the original uncompressed bytes of the selected full UAS, not a compact projection, parsed events, reconstructed bytes, or JSON canonicalization. It MUST reject a symlink at the source path or its immediate parent and enforce the input caps of 64 MiB per file and 10 MiB per physical record, including its delimiter. It MUST run the existing UAS `inspect-checkpoint` verifier on those bytes before projecting inventory from them and validate the session header and applicable run identity.

The [UAS checkpoint specification](/gh-aw/specs/unified-agent-session-specification/#351-cryptographic-checkpoint-normative) defines the verification rules. New UAS writers serialize records with RFC 8785 after redaction and grading. The terminal version-1 `session.checkpoint` hashes the original byte prefix before its line, including preceding delimiters and whitespace, and `eventCount` counts preceding messages including the format header and any grader results. Audit does not re-canonicalize the original UAS bytes. The verifier checks the collector envelope, algorithm, version, digest, count, and final positioning. The checkpoint is file metadata, not an inventory observation.

| UAS input | Required result |
| --- | --- |
| Valid terminal checkpoint | Set `execution.uas_integrity` to `"verified"` and copy only the verified `algorithm`, `digest`, `eventCount`, and `version` to `execution.uas_checkpoint`. |
| Readable historical UAS without a checkpoint | Set `"unverified"`, omit `uas_checkpoint`, and record `terminal UAS checkpoint unavailable`; continue to project eligible evidence. |
| No UAS file | Set `"unverified"`, omit `uas_checkpoint`, and record `unified session evidence unavailable` and missing workflow, job, and session identities. Do not manufacture evidence or request historical contents without qualifying execution provenance. |
| Invalid checkpoint or unusable UAS | Fail the export, rather than downgrading to `"unverified"` or trying another copy. This includes unsupported checkpoint versions, malformed or duplicate checkpoints, digest or count mismatches, trailing content, and reader, verifier, or session parsing failures. A stale `run.obom.agbom.json` MUST NOT stand for the failed export. |

A consumer MUST distinguish an unverified export from a verified checkpoint reference. A `"verified"` claim without a well-formed version-1 checkpoint reference MUST NOT be used as verified provenance. A consumer MUST NOT infer byte verification of a separately supplied UAS from the reference alone. To verify that artifact independently, it MUST run the UAS verification rules on the original bytes and compare all four fields to the reference.

## 4. Execution provenance and SBOM binding

*Normative.*

### 4.1 Execution fields

The producer MUST emit `x-gh-aw.execution` with the fields below and MUST omit unavailable optional fields rather than invent identities. All scalar fields in this table are strings; `uas_checkpoint` is an object.

| Field | Source and meaning |
| --- | --- |
| `run_id` | Audited GitHub Actions run ID in decimal. A workflow-origin `workflow.info` record must match that run; conflicting workflow references or workflow SHAs across such records invalidate session evidence. |
| `run_attempt` | Recorded `workflow.info` `runAttempt` or `run_attempt`, normalized to a positive decimal string. Not assumed to be `1`. |
| `workflow_id` | Recorded workflow reference or ID without its `@` suffix, when it matches `owner/repository/.github/workflows/<file>.yml` or `.yaml`. This identifies the workflow path, not a commit. |
| `job_id` | The logical name `"agent"` when a workflow-origin `workflow.job_result` records `jobId: "agent"`; not a numeric Actions job ID. |
| `session_id` | Native `sessionId` or `session_id` from an agent-phase agent `session.init` or `session.start` without a non-null parent tool-use or tool-call ID. No synthesized run-to-session mapping. |
| `compiler_version` | Recorded GH-AW `cliVersion` or `cli_version` from `workflow.info`; not the engine version, the current audit binary's version, or a version inferred from the SBOM. |
| `uas_integrity`, `uas_checkpoint` | The result and optional verified checkpoint reference from §3.2. `eventCount` and `version` inside the reference are integers. |
| `workflow_ref`, `workflow_sha`, `workflow_source` | Authorized historical workflow path (without `@`), immutable revision, and source label from §4.2. They can be present even when retrieval fails. |
| `lock_sha256`, `workflow_hash` | Lowercase SHA-256 of the exact retrieved lock bytes, and the workflow Markdown body hash recorded in lock metadata. The latter can be the empty string for a lock without a recorded body hash. |
| `sbom_sha256`, `sbom_ref` | Lowercase SHA-256 of the exact published companion bytes, and its CycloneDX BOM-Link `urn:cdx:<uuid>/<document-version>#<root-bom-ref>`. Present only after successful companion validation and write. |

### 4.2 Historical selection and binding

The producer MUST use an executing workflow's recorded `@` reference and an immutable 40- or 64-hex revision, corroborated by cached GitHub Actions API run metadata (`run.json`) for the requested run. For a top-level workflow, the API repository and path must agree with the recorded execution and the revision comes from the runner's `workflow_sha`/`workflowSha` or a commit-valued `@` suffix. For a reusable workflow, the exact recorded reference must match a `referenced_workflows[].path` receipt carrying the revision. Incompatible path or revision claims MUST NOT authorize a fetch. The producer MUST NOT substitute a PR `head_sha`, a generic run SHA, the current checkout, or today's resolution of a mutable branch or tag. Only `.lock.yml` paths qualify.

The producer MUST label `workflow_source` as `runner-reported workflow SHA; not independent cryptographic attestation` or, when the matching API receipt supplies the binding, `GitHub Actions API referenced_workflows receipt; not cryptographic attestation`. It MUST fetch the historical lock as raw bytes at the selected revision and obtain any lock-derived inventory from the manifest embedded in those bytes, not current compiler defaults. An absent manifest contributes no declarations; an invalid manifest is an evidence gap, not a reason to substitute local declarations.

The producer MUST retrieve the historical `.lock.cdx.json` from the same revision. If the request returns HTTP 404 or the retrieved document fails the existing lock binding check, it MUST attempt regeneration using only the fetched lock and the unchanged SBOM exporter. The binding check validates CycloneDX 1.7, a single SBOM root kind, the root's exact lock SHA-256, and the recorded workflow body hash when present. The producer MUST NOT retry an authorization denial with other credentials or treat it as a missing companion. Before publishing `workflow.sbom.cdx.json` it MUST recheck binding, read a canonical UUID serial, a positive document version, and a nonempty root `bom-ref`; it then records the digest and BOM-Link from the published bytes. Missing or unusable historical evidence follows §7.

A consumer verifying the companion MUST check the bytes against `sbom_sha256`, check the link's serial, document version, and root reference, and check the existing lock/body binding when the historical lock is available. A matching digest or BOM-Link is not a signature or proof of deployed dependencies.

## 5. Component graph and collection

*Normative.*

### 5.1 Graph identity and state

The producer MUST use `owner/repository/.github/workflows/<file>` as `agent.agent_id` when a supported full workflow reference with an `@` suffix is recorded; otherwise use `"gh-aw"`. The workflow-path identity excludes the ref suffix and does not identify a run, job, session, engine process, or model.

The producer MUST merge component evidence by `(kind, owner, name)`, using the ACS type as `kind` and the empty string when owner is unknown. A known model provider is its owner; MCP tools use the server name and native tools use `agent-native`. Component IDs MUST be `gh-aw:<kind>:<digest>`, where `<digest>` is lowercase hexadecimal SHA-256 of the RFC 8785 canonical JSON object with exactly `kind`, `owner`, and `name`. IDs do not include version, run identity, or observation state. A changed owner or alias can produce a different ID; consumers MUST NOT assume a provider-less declaration and a provider-qualified observation refer to the same component.

Each component MUST carry `registration_provenance` with `provenance_id` equal to `<component-id>:registration`. The producer MUST choose `origin` and `source_id` in this priority order:

| Evidence on the merged component | `origin` | `source_id` |
| --- | --- | --- |
| Available | `tool_output` | `runtime-discovery` |
| Otherwise declared | `system` | `workflow-configuration` |
| Neither | `tool_output` | `unified-session-observation` |

These labels describe evidence origin, not authenticated identity or trust. Component `x-gh-aw.declared` and `available` MUST be independent booleans. `x-gh-aw.usage.used` and `observed`, when populated, MUST be separate ID lists; either can refer to a native or partial component. They do not count calls or prove success. A component present only in `observed` or `used` is not thereby declared or available. A false availability flag means no positive availability was recorded for that component, not confirmed unavailability. Explicit failed discovery can be recorded separately as `availability: "unavailable"` on a component.

Both the native `components` array and `x-gh-aw.partial_components` MUST be ordered by ID. A record without the necessary ACS metadata belongs only in the extension, not in native `components`; the producer MUST NOT invent required values. The producer MUST limit native server `mcp_server_fields.tools` and capability `agent_capability_fields.tools` to corresponding native tool IDs that are declared or available. Capability `mcp_servers` targets a native server identified by the capability's owner. Component extension `x-gh-aw.tools` on a server can reference partial as well as native declared or available tools. Referenced lists are sorted; an empty native server `tools` list does not prove that its gateway exposed no tools.

The producer MUST emit native `components` as an array, even when empty. In `x-gh-aw`, `partial_components`, `runtime_observations`, and `inventory_changes` are arrays when populated and `null` otherwise; `usage` is an object, empty when no usage states are recorded. These empty representations are not completeness claims.

### 5.2 Evidence by category

The producer MUST apply the following evidence limits. The separate `runtime_observations` extension holds facts outside the ACS component vocabulary and supplemental model or inference metadata. For present UAS evidence, absent observations in the engine, container, model, inference-endpoint, or execution-environment categories can yield an unresolved `<kind>-observation-unknown` marker, not a positive availability claim.

| Category | Evidence projected | Limits and native representation |
| --- | --- | --- |
| Engine and runner | Declared engine and reported versions of GH-AW, firewall, and gateway from `workflow.info`; native engine identity/version from agent `session.init` or `session.start`; selected activation runner OS, architecture, image OS and image version. | `runtime_observations`, not native ACS components. A start without an engine version does not establish an observed version. Activation runner metadata is not engine-host attestation. |
| Models and inference | Configured aliases; available aliases and inference capabilities from agent-phase firewall `model.inventory`; aliases reported at agent startup as observed; firewall token-usage or request-stage routing aliases as used. Request evidence can retain a sanitized endpoint origin or a recognized relative inference API route with unknown origin. | Model records are partial: aliases are neither immutable weights nor model versions and do not establish endpoints or context-window sizes. Routing selection alone does not show a request. A request endpoint alone does not register an available capability. |
| MCP servers and tools | Historical manifest and agent-phase `mcp.configuration` for declarations; validated gateway discovery (§5.3) for availability, server version and logical endpoint. MCP tool calls or `tools/call` requests, agent tool execution starts, and successful safe-output results supply usage evidence. | A server requires a reported version and accepted endpoint for native placement. Gateway server version does not establish tool version. A native `tool` requires version, provider, and capability; the current UAS tool sources record no per-tool version, so these tool entries are partial. Manifest `*` may remain in the declared allowlist; it is not evidence for any named tool. |
| Native tool availability | `availableTools` on eligible agent-phase `session.init` or `session.start`; names of the form `mcp__<server>__<tool>` are assigned to the recorded server, other accepted names to `agent-native`. | A reported tool can be available and unused. A missing list is unknown, not empty. Neither native-only engine coverage nor coverage of mid-run changes is guaranteed. |
| Capabilities and knowledge | Manifest MCP configuration can supply a declared capability. Firewall inventory can indicate available or explicitly unavailable inference providers. Successful agent `history.retrieval` records use of the `session-history` knowledge source (`source_type: "other"`). | Declared or available capabilities can be native; request-only inference metadata stays partial or supplemental. History retrieval does not inventory arbitrary knowledge providers, data, or schemas. |
| Memory | Declared cache memory, named historical manifest memories, and memory-origin `memory.push` observations. | Native placement requires a known store type and evidenced session scope in this projection. A cache store type alone or a push does not establish scope, contents, or complete coverage. |
| Skills | Historical manifest declarations; `skill.inventory` with source, scope, and available SHA-256 of `SKILL.md`; agent `skill.invoked` for use. Collector `agbom.skills` supplies effective `x-gh-aw.enabled` per declaration and `load_status` in `x-gh-aw.runtime_observations`. | Always partial with current evidence. The `SKILL.md` digest is not the ACS digest of the complete loadable artifact. No definition body is exported. |
| Agent peers | Declared `subagentModels` names and model aliases, and native agent subagent starts. | Always partial with current evidence. A local subagent start does not establish an A2A endpoint, protocol version, or Agent Card. |
| Network and gateway container | Firewall HTTP-access hostnames; matching-run and matching-attempt `runtime.container` from `mcp-logs/runtime-container.json` for the MCP gateway. | Network access alone has unknown inference attribution. Gateway image-config SHA-256 and reported registry RepoDigests are distinct observations, not registry or runtime attestation. A missing registry digest is unknown, not derivable from the config digest or a mutable tag. |

The producer MUST use event types with their expected source component and, where required, phase and collector path. It MUST NOT use generic agent tool output as model or container evidence. The regular observation pass excludes detection-phase records. The producer MUST emit `x-gh-aw.completeness: "incomplete"` and sorted, deduplicated `missing` reasons. Current exports explicitly warn that native tool availability, knowledge sources, memory stores, and agent peers may be incomplete; partial components add a missing-required-fields reason. Consumers MUST NOT treat absence from the graph, usage lists, or change lists as proof of absence during execution.

### 5.3 Discovery snapshots and changes

Gateway discovery is a startup snapshot. The producer MUST derive gateway availability from the post-initialization MCP `tools/list` result, not configured tool names or recorded calls. The startup probe follows MCP `initialize` and `notifications/initialized`; a successful empty list is still positive gateway discovery, while a failed probe can be recorded as unavailable at that point. A `nextCursor` means the recorded list is partial; this probe does not follow it. The UAS normalizer also bounds projection to 1,000 servers and 10,000 input tool slots per server, filters identifiers, deduplicates names, and marks a list partial if entries are lost. The export records `tool_list: "partial"` when `toolListComplete` is false. The only accepted gateway endpoint is `urn:gh-aw:mcp-gateway:<server>`, a logical identifier, not a backend URL.

The producer MUST use `mcp.inventory` only with agent-phase MCP provenance, the recorded path `mcp-logs/runtime-inventory.json` or `agent/mcp-logs/runtime-inventory.json`, and matching run and run attempt. The inventory includes accepted discovered tools even if they were never called. This snapshot does not subscribe to tool-list changes and does not produce MCP availability deltas.

For native session events that carry an `availableTools` array, the producer MUST compare consecutive accepted lists per `agent:<sourceEngine>` (the recorded engine can be empty). The first list establishes a baseline, unchanged lists produce no delta, and subsequent differing lists contribute `added` or `removed` labels of the form `<owner>/<name>` to `x-gh-aw.inventory_changes`, not component IDs. An explicit empty list can record removals; a missing list cannot. These deltas describe differences between reported engine snapshots, including any MCP-qualified names in those snapshots. They do not evict earlier available entries from the run inventory and do not constitute ACS `agbom/changed` messages.

## 6. Document and inventory digests

*Normative.*

| Digest | Exact input | Meaning |
| --- | --- | --- |
| `execution.uas_checkpoint.digest` | Exact, uncompressed prefix of the original UAS JSONL before its checkpoint line (§3.2). | Integrity of bytes in a separate artifact. |
| `agbom_hash` | RFC 8785 JSON Canonicalization Scheme (JCS) applied to the complete AgBOM object with only its top-level `agbom_hash` removed. | ACS document integrity, including generation time, execution provenance, usage, and every emitted extension. |
| `x-gh-aw.inventory_sha256` | JCS applied to the versioned GH-AW inventory projection specified below. | Comparison of represented declared or available inventory under the same projection version. |

All three values use lowercase hexadecimal SHA-256. The producer MUST compute the inventory digest using an object with exactly `projection_version: 1`, `agent`, `components`, and `partial_components`. Use the emitted agent object and select the merged component objects with `x-gh-aw.declared` or `available` equal to `true` from each respective array in ID order, **after** link generation. Preserve the full selected objects, including registration provenance and component-level extensions and links. Use JSON `null`, not `[]`, for either empty selection. Do not include the timestamps, execution block, usage lists, runtime observations, change list, completeness reasons, or observation-only components in this projection. Later evidence can still change the merged fields of a selected component and therefore change the inventory digest; it is not a configuration-only hash.

The producer MUST insert the inventory digest before computing `agbom_hash`, then serialize the sealed document canonically and append one LF. The LF is not part of either canonical JSON hash input. The producer MUST NOT write either AgBOM digest back to the UAS or SBOM, or include `agbom_hash` in its own input. The dependency is one-way: finalized evidence feeds the projection, the projection digest enters the AgBOM, and the full AgBOM is sealed last.

For both AgBOM digests, JCS MUST sort object member names by their unescaped UTF-16 code units, preserve array order, and serialize strings without Unicode normalization. It uses ECMAScript serialization for finite IEEE 754 binary64 numbers; for example, negative zero becomes `0`. A consumer MUST reject duplicate decoded member names, invalid UTF-8, lone surrogates, and numbers outside the finite binary64 range rather than silently replacing them before hashing. These rules apply to AgBOM JSON, not the UAS byte stream.

A consumer accepting a document as profile output MUST require and verify the document hash. A consumer checking inventory equivalence MUST recompute the declared projection version and compare only verified inventory digests of the same version; an unknown version does not support comparison. Equal inventory digests do not establish equal usage, evidence completeness, or execution. Consumers MUST tolerate unknown extension fields and include them when verifying `agbom_hash`; an unknown field inside a selected component object also participates in projection version 1.

*Implementation note.* GH-AW implements JCS internally in Go using the standard library, without a third-party canonicalization dependency. The native `ValidateAgBOM` helper checks the ACS schema and, when `agbom_hash` is present, checks the original JSON for ambiguous input before verifying the digest. It does not by itself require the profile extension, check the inventory digest, verify the UAS, or establish trust.

## 7. Privacy and failure handling

*Normative.*

The producer MUST project allowlisted evidence fields, not copy raw records or configuration objects. It MUST exclude credential fields, auth headers, connection parameters, prompts, transcripts, tool definitions and schemas, raw tool inputs and outputs, skill bodies, and memory contents. A recorded HTTP(S) inference endpoint is reduced to its scheme and host (including an optional port), with no user info, request path, query, or fragment. Only recognized relative inference routes can retain a path; they do not imply an origin. Gateway `nextCursor` and private backend URLs are not published. Opaque identifiers, infrastructure names, and accepted digests can still disclose operational metadata; identifier syntax checks are not general secret detection.

The producer MUST report unavailable historical binding in `missing` without embedding raw API diagnostics. Session evidence failures and export schema failures are fatal; unavailable historical provenance, retrieval, or companion validation can leave an incomplete AgBOM. When attempting a new historical binding, the producer removes any old companion before retrieval and MUST NOT reference an old or unvalidated SBOM. Consumers MUST NOT infer a binding just because a file exists alongside the AgBOM.

## 8. Compliance testing

*Normative matrix; informative repository evidence and execution notes.*

Tests apply to the role listed. Run the cases with fixed bytes, fixed time where possible, and stubbed historical fetches. No live workflow, MCP backend, or CAO installation is required. Rows marked **independent** specify checks for profile consumers; they do not assert that a separate importer or a single end-to-end test exists in this repository.

The [ACS Go Guardian conformance report](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/reference-implementations/agt-go/docs/conformance.md) covers ACS-Core protocol behavior, which is outside this profile. GH-AW reuses the Go reference implementation's [pinned JCS vectors](https://github.com/GenAI-Security-Project/agent-control-standard/tree/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/reference-implementations/agt-go/internal/jcs/testdata) for AgBOM hashing only. The tests run offline with the pinned schemas and do not establish Guardian, ACS-Core, or Inspect protocol conformance.

| Test ID | Role | Procedure and expected result | Repository evidence |
| --- | --- | --- | --- |
| T-AGB-001 | Producer, consumer | Validate the pinned upstream fixture offline. Reject an unsupported version, CycloneDX OBOM, or a required-field-deficient skill inserted into native `components`. | `TestAgBOMUpstreamFixture`, `TestValidateAgBOMRejectsCycloneDX`; `pkg/bom/agbom.go`. |
| T-AGB-002 | Producer | Run a full cached audit without job logs or AI; obtain `run.obom.agbom.json`. Do not write it for job, step, or grouped scope. Without a session, export unverified, incomplete inventory. | `TestAuditBOMCachedNoSessionAndScope`, `TestAuditBOMFullCachedAuditExportsWithoutJobsOrAI`. |
| T-AGB-003 | Producer, consumer | Use fixed UAS vectors and mutate the original bytes, count, version, or terminal framing. Copy the four fields only when valid; absent remains unverified, invalid fails without a stale AgBOM. Independently verify against the raw UAS, not a parsed array. | `TestAuditBOMUsesOriginalTerminalCheckpoint`; UAS T-UAS-095–097 and `session_artifact.test.cjs`. |
| T-AGB-004 | Producer | Provide matching top-level and reusable run metadata, then a foreign run, conflicting workflow claims, or only `head_sha`. Use only the eligible lock revision and never fetch against conflicting evidence. | `TestAuditBOMExecutionProvenance`, `TestAuditBOMTopLevelReportsRunnerTrust`, `TestAuditBOMRejectsConflictingRuntimeProvenance`, `TestAuditBOMRejectsConflictingAndForeignSessions`. |
| T-AGB-005 | Producer, consumer | Provide valid, stale, missing (404), and denied (401/403) companion responses. Reuse or regenerate only from the bound lock; on denial, do not retry, retain a stale binding, or leak diagnostics. Independently match companion bytes, BOM-Link and lock binding. | `TestAuditBOMHistoricalCompanion`, `TestAuditBOMMissingEvidenceAndAccess`, `TestSBOMCollector`; independent companion checks per §4.2. |
| T-AGB-006 | Producer, consumer | Record two available tools, call only one, then supply a changed native list. Keep the unused tool available without marking it used, keep the previous inventory after a removal, and resolve IDs across native and partial records without inventing versions. | `TestAuditBOMAvailabilityAndUsageAreIndependent`; `linkAuditAgBOMTools` and `completeAuditAgBOMComponent` in `audit_agbom.go`. |
| T-AGB-007 | Producer | Supply a paginated first list and matching then stale attempt metadata. Preserve accepted discovered names and partiality without publishing the cursor; ignore the stale snapshot. | Pagination case in `mount_mcp_as_cli.test.cjs`; matching-run gateway test in `unified_session.test.cjs`; `auditMCPInventory` in `audit_bom_evidence.go`. |
| T-AGB-008 | Producer | Add secrets to endpoint URLs, prompts or tool payloads and use false-source events. Export only allowed metadata. Distinguish image-config digest from registry RepoDigests and reject foreign or stale container evidence. | `TestAuditBOMObservationsAndSecrets`, `TestAuditBOMRecordedContainerTelemetry`. |
| T-AGB-009 | Producer, consumer | Recompute both JSON hashes independently. Change only generation time, execution, or usage without changing selected records: only the document hash changes. Change a selected record or its link: both change. Reorder object keys: neither changes. Reject a wrong hash or duplicate member in a hashed document; decline unsupported projection comparison. | `TestAgBOMUpstreamFixture`, `TestAgBOMCanonicalDocumentHash`, `TestAuditBOMAvailabilityAndUsageAreIndependent`, `TestAuditBOMUsesOriginalTerminalCheckpoint`; independent checks per §6 and Appendix A. |
| T-AGB-010 | Producer, consumer | Match all six upstream canonical JSON outputs byte-for-byte and all 5,000 ECMAScript number spellings. Reject duplicate decoded members, invalid UTF-8, lone surrogates, overflowing numbers, and invalid or extra JSON values. | `TestCanonicalizeJSONACSGoReferenceVectors`, `TestCanonicalizeJSONACSGoES6Numbers`, and `TestCanonicalizeJSONRejectsInvalidOrAmbiguousInput`; the upstream AgBOM fixture also checks its published digest. |

The Go evidence is in `pkg/bom/`, `pkg/cli/audit_bom_test.go`, and `pkg/workflow/sbom_test.go`. To run the focused Go suite from the repository root:

```bash
go test ./pkg/bom ./pkg/cli ./pkg/workflow -run 'AgBOM|CanonicalizeJSON|AuditBOM|SBOM' -count=1
```

## 9. References

### Normative references

- [RFC 2119: Key words for use in RFCs to Indicate Requirement Levels](https://www.ietf.org/rfc/rfc2119.txt).
- [RFC 8785: JSON Canonicalization Scheme (JCS)](https://www.rfc-editor.org/rfc/rfc8785).
- OWASP ACS Inspect AgBOM v0.1.0, pinned to `900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4`: [Inspect document format](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/docs/spec/inspect/README.md), [document schema](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/specification/v0.1.0/agbom/document.json), [component schema](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/specification/v0.1.0/agbom/component.json), and [provenance schema](https://github.com/GenAI-Security-Project/agent-control-standard/blob/900f6d7b2aa1d39a07e8e0de3e7fb53ef423cab4/specification/v0.1.0/provenance.json). Only the format and schemas are normative here; ACS protocol requirements are outside this profile.
- [Unified Agent Session checkpoint contract](/gh-aw/specs/unified-agent-session-specification/#351-cryptographic-checkpoint-normative) and [fixed checkpoint vectors](/gh-aw/schemas/session-checkpoint-vectors.json).
- [CycloneDX 1.7 JSON reference](https://cyclonedx.org/docs/1.7/json/) for the separate software SBOM.

### Informative references

- [Audit operational inventories](/gh-aw/reference/audit/#operational-inventories) and [CycloneDX workflow inventories](/gh-aw/reference/compilation-process/#cyclonedx-workflow-inventories).
- [AgBOM migration PR #84935](https://github.com/github/gh-aw/pull/84935) and [UAS checkpoint PR #84858](https://github.com/github/gh-aw/pull/84858).
- Implementation: [`audit_agbom.go`](https://github.com/github/gh-aw/blob/ed6fed012025df2b6128fba7752542595302efde/pkg/cli/audit_agbom.go), [`audit_bom.go`](https://github.com/github/gh-aw/blob/ed6fed012025df2b6128fba7752542595302efde/pkg/cli/audit_bom.go), [`audit_bom_evidence.go`](https://github.com/github/gh-aw/blob/ed6fed012025df2b6128fba7752542595302efde/pkg/cli/audit_bom_evidence.go), [`pkg/bom/agbom.go`](https://github.com/github/gh-aw/blob/ed6fed012025df2b6128fba7752542595302efde/pkg/bom/agbom.go), and [`pkg/bom/canonical_json.go`](https://github.com/github/gh-aw/blob/ed6fed012025df2b6128fba7752542595302efde/pkg/bom/canonical_json.go).

## 10. Appendices

*Informative.*

### Appendix A: Examples

This complete, pretty-printed document represents run `42` at a fixed generation time with no UAS or historical binding. Its inventory hash input is `{"agent":{"agent_id":"gh-aw"},"components":null,"partial_components":null,"projection_version":1}`. The native graph remains `[]`; substituting `[]` for either empty *projection* selection would produce the wrong inventory digest.

```json
{
  "agbom_hash": "118e260d5012aa4ef1669890b244d820a643ef267d5d46097fa78a1b8749ce0d",
  "agbom_version": "0.1.0",
  "agent": { "agent_id": "gh-aw" },
  "components": [],
  "generated_at": "2026-12-05T12:00:00Z",
  "x-gh-aw": {
    "completeness": "incomplete",
    "execution": { "run_id": "42", "uas_integrity": "unverified" },
    "inventory_changes": null,
    "inventory_sha256": "9f4578c128a9e38517e262f3b82bdf267cfc2cb1dbb0edc0667be84b04691353",
    "missing": [
      "agent peers may be incomplete; engine metadata varies",
      "historical SBOM unavailable: immutable execution provenance unavailable",
      "job_id unavailable",
      "knowledge sources may be incomplete; engine metadata varies",
      "lock-sha256 unavailable",
      "memory stores may be incomplete; engine metadata varies",
      "native tool availability may be incomplete; engine metadata varies",
      "session_id unavailable",
      "unified session evidence unavailable",
      "workflow_id unavailable"
    ],
    "partial_components": null,
    "projection_version": 1,
    "runtime_observations": null,
    "usage": {}
  }
}
```

For an available but unused `list_issues` tool from `github`, its ID is `gh-aw:tool:6178313efea46bdf8cb4dede68b50bd4f1673deeeb1723f4d0b663cbadc4b136`. If no tool version is known, find it in `partial_components` with `available: true` and no corresponding `usage.used` entry. Using the tool later does not promote it to native `components`. Using the server's version as the tool version or inserting the partial record in the native tool list would be incorrect.

### Appendix B: Failure diagnostics

The exporter does not define profile-specific numeric error codes. `invalid UAS checkpoint evidence` identifies a failure to verify a present checkpoint: recover the original artifact and verify it again; do not strip the checkpoint to get unverified output. `historical SBOM unavailable` is a reason in an incomplete export rather than an integrity verdict on the UAS. A consumer seeing `ACS AgBOM hash mismatch` should obtain a fresh copy rather than accept the changed document by removing its hash.

### Appendix C: Security considerations

An embedded checkpoint detects changed bytes relative to the embedded digest. Anyone who can replace both the UAS prefix and the checkpoint can make a new internally consistent UAS. Removing the entire checkpoint can look like a historical artifact unless a verifier has an independent expectation that one exists. Neither the checkpoint, a document hash, an inventory digest, nor the historical SBOM binding authenticates the producer. Run and attempt checks help exclude stale or unrelated telemetry; they do not defend against hostile writes to both evidence and metadata. Use independently trusted provenance where authenticity is required, and apply access controls to the exported metadata.

### Appendix D: Verification lifecycle

A small [TLA+](https://lamport.azurewebsites.net/tla/tla.html) model can check publish ordering, especially if the exporter adds coordination for concurrent readers or writers. Start with a possible stale AgBOM, no current verdict, and no seal. Model clearing stale output, accepting original evidence (`valid`, `absent`, `invalid`, or `no-file`), binding or omitting the companion, sealing, and publishing. Suggested invariants are `InvalidNeverPublishes` (§3.2), `VerifiedReferencesOriginal` (§3.2), `CompanionReferenceRequiresBinding` (§4.2 and §7), and `SealFollowsProjection` (§6). A minimal TLC configuration can use one run, two attempts, a stale or absent initial output, and each evidence verdict and binding outcome. This is a model suggestion, not an ACS protocol model or a completed model-checking result.

## 11. Change log

### Version 0.2.0 (Working Draft)

- **Added**: T-AGB-010, offline conformance checks against the pinned ACS Go JCS vectors and ECMAScript number corpus; clarified that this coverage does not establish ACS protocol conformance.

### Version 0.1.0 (Working Draft)

- **Added**: Native ACS AgBOM output, UAS verification, execution provenance, SBOM binding, evidence projection, and producer/consumer compliance cases.

Future incompatible profile changes increment the major version, backward-compatible additions increment the minor version, and corrections or clarifications increment the patch version.
