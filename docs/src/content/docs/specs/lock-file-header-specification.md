---
title: Lock File Header Specification
spec: true
description: Wire format, field semantics, and compatibility for gh-aw-metadata and gh-aw-manifest in compiled workflow lock files
sidebar:
  order: 1368
---

# Lock File Header Specification

**Version**: 1.0.0\
**Status**: Working Draft\
**Editors**: GitHub Agentic Workflows Team\
**Latest Version**: [Lock File Header Specification](/gh-aw/specs/lock-file-header-specification/)

## Abstract

This specification defines the two machine-readable comments at the start of a compiled GitHub Agentic Workflows `.lock.yml` file: `gh-aw-metadata`, which identifies the lock schema and records compilation settings and hashes, and `gh-aw-manifest`, which records the compiled inventory, policy settings, and projected Markdown metadata.

## Status of This Document

This is a working draft maintained in the `github/gh-aw` repository. It describes the current compiler output and distinguishes it from legacy input accepted by existing readers. The document version is independent of both wire versions.

## Table of Contents

1. [Introduction](#1-introduction)
2. [Conformance](#2-conformance)
3. [Header framing](#3-header-framing)
4. [Lock metadata](#4-lock-metadata)
5. [Lock manifest](#5-lock-manifest)
6. [Reader compatibility](#6-reader-compatibility)
7. [Compliance testing](#7-compliance-testing)

[Appendices](#appendices) · [References](#references) · [Change Log](#change-log)

## 1. Introduction

The header exposes compile-time facts without requiring readers to interpret GitHub Actions jobs or parse the YAML document. This specification covers the comment framing and JSON payloads, not the human-readable banner, executable workflow YAML, or the policies that use the header.

## 2. Conformance

An **emitter** conforms by satisfying the emission requirements in Sections 3–5. A **reader** conforms by satisfying the applicable requirements in Sections 5.2 and 6. A reader claiming only extraction does not thereby claim schema validation, Markdown metadata reconstruction, or authorization.

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in [RFC 2119](https://www.ietf.org/rfc/rfc2119.txt).

## 3. Header framing

When headers are enabled and metadata serialization succeeds, an emitter with a frontmatter hash available MUST write `# gh-aw-metadata: ` as the first line's prefix and `# gh-aw-manifest: ` as the second line's prefix. Each prefix includes one ASCII space after the colon and is followed by exactly one compact [JSON](https://www.rfc-editor.org/rfc/rfc8259) object and a line feed. There MUST NOT be a BOM, blank line, or decorative comment before or between these lines. JSON member order is not significant.

With headers enabled but no frontmatter hash, the emitter MUST omit `gh-aw-metadata` and write `gh-aw-manifest` first. If metadata serialization fails, the compiler falls back to `# frontmatter-hash: ` followed by the digest on the first line and writes `gh-aw-manifest` on the second line. If manifest generation or serialization fails, compilation MUST fail rather than publish a lock without the manifest. Header-suppressed output, such as editor previews, omits both comments.

In the serialized manifest, the emitter MUST encode the dollar sign in each literal `${{` as `\u0024`. Readers MUST decode the JSON normally: the escaping does not change the decoded value.

## 4. Lock metadata

For current output, `schema_version` MUST be the string `"v4"` and `frontmatter_hash` MUST be present whenever `gh-aw-metadata` is emitted. The other members are omitted when their values are empty or false.

| Member | JSON type | Meaning |
| --- | --- | --- |
| `schema_version` | string | Lock metadata schema identifier, not the compiler release. |
| `frontmatter_hash` | string | Lowercase 64-digit hexadecimal SHA-256 digest from the [frontmatter hash algorithm](/gh-aw/specs/frontmatter-hash-specification/). |
| `body_hash` | string | Lowercase 64-digit hexadecimal SHA-256 digest of the workflow body and the collected bodies of transitive imports, when computed. Used for full stale checking. |
| `stop_time` | string | Compiled workflow stop time, when configured. |
| `compiler_version` | string | Compiler version recorded for a release or action-tagged build when available. |
| `docs` | string | Workflow documentation location. |
| `strict`, `dry_run` | boolean | Effective compile-time strict mode and dry-run mode, respectively. Omission means `false` in current output. |
| `agent_id`, `agent_model` | string | Primary engine ID and statically configured model. |
| `detection_agent_id`, `detection_agent_model` | string | Separately configured threat-detection engine ID and model, not inherited defaults. |
| `engine_versions` | object of strings | Engine identifiers mapped to their recorded version strings. |
| `engine_base_url_customized` | boolean | `true` when Copilot uses custom provider or base-URL routing; otherwise omitted. |
| `agent_image_runner` | string | Trimmed scalar `runs-on` value, or compact JSON **inside a string** for a structured `runs-on` value. |

To compute `body_hash`, normalize each body by replacing CRLF with LF and trimming leading and trailing whitespace. Place the normalized workflow body first, then the collected import bodies sorted by normalized text. Hash the UTF-8 bytes of these parts joined with `\n---\n`. The import collector visits each resolved path once and skips imports it cannot read or whose frontmatter and body it cannot extract.

## 5. Lock manifest

### 5.1 Inventory and policy fields

The emitter MUST include `version`, `secrets`, `actions`, `mcp_servers`, `admission`, `threat_detection`, and `agent_metadata` in its current output. `version` MUST be the integer `1`, independent of the metadata `schema_version`. The three required arrays MUST be `[]` when empty; `agent_metadata` MUST be `{}` when empty. `admission` MUST be present even when `false`. Empty optional arrays, maps, and strings and false optional booleans are omitted.

| Member | JSON type | Meaning |
| --- | --- | --- |
| `version` | integer | Manifest schema identifier. |
| `secrets` | array of strings | Secret names, not values. Strip the `secrets.` prefix, deduplicate, and sort. |
| `dynamic_secret_references` | array of strings | Trimmed, nonempty dynamic references encoded as `sha256:` followed by lowercase hexadecimal SHA-256, deduplicated and sorted. |
| `actions` | array of objects | Each entry has `repo` and `sha`, and may carry `version`. `repo` can include an action or reusable workflow path; `sha` is the ref after `@` and can be a tag, not just a commit digest. `version` records the inline version label or falls back to the ref. Deduplicate and sort by `(repo, sha)`. |
| `skills`, `plugins` | arrays of strings | Nonempty compiled skill and plugin references, deduplicated and sorted. |
| `resolution_failures` | array of objects | Action pinning failures with nonempty, trimmed `repo`, `ref`, and `error_type`. Deduplicate and sort by that tuple. |
| `containers` | array of objects | Each entry has `image` and may have `digest` and `pinned_image`. Keep the first entry per nonempty image and sort by image. |
| `redirect` | string | Trimmed workflow redirect target. |
| `has_pull_request`, `has_pull_request_target` | boolean | Presence of the corresponding event in the workflow's effective `on` configuration. Omission means `false` in current output. |
| `memory_validation_scripts` | array of objects | Each entry has a `memory` identifier of the form `kind:id` and at least one of `sha256` (script digest) or `json_schemas_sha256` (digest of the serialized schema list). Digests are lowercase hexadecimal SHA-256. Sort by `memory`. |
| `mcp_servers` | array of objects | Each entry has a server `name` and may have `tools`, an array of tool names. Servers are sorted by name; tool names are deduplicated and sorted. When a `github` entry includes `tools`, the emitter MUST include `tools_source`: `allowed` identifies the `tools.github.allowed` list enforced by the gateway on `tools/list` and `tools/call`; `toolsets-snapshot` identifies an informational snapshot from the compiler catalog. With toolsets alone, the upstream GitHub MCP server determines toolset membership at runtime; the snapshot is not a per-server filter. Older manifests may omit `tools_source`; readers MUST NOT infer an allowlist from `tools` alone. |
| `threat_detection_suppressions` | array of objects | Configured suppressions, each with `rule`, `reason`, and optional `expires` strings. |
| `threat_detection` | object | `mode` is `enabled`, `disabled`, or `conditional`; only conditional mode includes a `condition` expression string. |
| `admission` | boolean | Whether [admission integration](/gh-aw/specs/admission-service-specification/) was compiled in, not whether any run was admitted. |
| `safe_output_authorization` | object of strings | Authorization coverage by safe-output name when collected. |
| `webhook_subscriptions` | array of objects | Normalized [gateway subscription declarations](/gh-aw/specs/webhook-gateway-specification/), each with its own `schema_version`. Omitted for native-only workflows. |
| `work_queue` | object | Present as `{"worker":true}` for a [work-queue worker](/gh-aw/specs/work-queue-specification/); otherwise omitted. |
| `agent_metadata` | object | Inline portion of projected Markdown artifact metadata, keyed by source hash prefix. |
| `metadata_refs` | object of objects | Artifact keys mapped to destination-to-source JSON Pointer maps. |
| `metadata_errors` | object of strings | Artifact keys mapped to compiler-recorded errors. |

### 5.2 Markdown metadata projection

The emitter MUST use lowercase hexadecimal SHA-256 source hash prefixes as `agent_metadata` keys. Each prefix MUST be at least 20 digits, extended only as far as needed to distinguish it from all other source digests in the catalog. The corresponding keys in `metadata_refs` and `metadata_errors` MUST be `artifact:<prefix>`. An artifact with no inline value can still appear in `metadata_refs` or `metadata_errors`. Empty object and null projections are not emitted inline. The compiler's internal `markdown_metadata` catalog is not a wire member.

A reference destination is an [RFC 6901 JSON Pointer](https://www.rfc-editor.org/rfc/rfc6901) into the artifact's value; `""` addresses the entire value. The source is a JSON Pointer under `/metadata/` or `/manifest/`, rooted at the two decoded headers. The emitter MUST NOT reference either header root or the manifest's projection maps. The emitter omits referenced object members and uses `null` placeholders for referenced array elements. A reader that reconstructs the projection MUST resolve the pointers against the same lock's headers and reject missing sources, overlapping destinations, or references that would overwrite inline data.

## 6. Reader compatibility

Readers MUST distinguish `gh-aw-metadata.schema_version` from `gh-aw-manifest.version` and MUST NOT assume that the presence of one object implies the presence of the other. Readers SHOULD ignore unrecognized members in supported wire versions. A reader interpreting a versioned payload MUST NOT treat an unsupported version as supported; extracting an object does not establish version support.

The following behaviors describe existing gh-aw readers:

| Reader | Behavior |
| --- | --- |
| Go metadata extraction and compatibility validation | Extraction locates the first matching JSON comment and reports decoding errors for a matched payload. If no JSON comment matches, extraction looks for the legacy `# frontmatter-hash:` comment with a 64-digit lowercase hexadecimal digest. The separate compatibility validator accepts that legacy form and schemas `v1`, `v2`, `v3`, and `v4`, and rejects missing metadata or an unsupported schema. `v2` added `strict`; `v3` added agent and detection-engine descriptors; `v4` added `body_hash`. |
| Go manifest extraction | Locates the first matching JSON comment and decodes it without validating the manifest version or checking that all current emitter fields are present. No match returns no manifest. The [safe update specification](/gh-aw/specs/safe-update-specification/#4-baseline-manifest-resolution-and-trust) defines how to handle an absent or untrusted baseline. |
| Shared JavaScript header extraction | Looks for exact prefixes in the first three lines and treats a malformed, non-object, or repeated header of either kind as unavailable. It rejects duplicate JSON member names and requires numbers to be safe integers in canonical decimal notation except under `manifest.agent_metadata`, where finite fractions are also accepted. This parser does not validate wire versions. |

Legacy acceptance is not an alternative emitter format. In particular, the Go extractors' more permissive placement and whitespace matching are not portable.

## 7. Compliance testing

| Test ID | Required outcome | Existing coverage |
| --- | --- | --- |
| T-LH-001 | Emit the two JSON comment lines before the banner, independent of logo settings. | `TestCompilerLockFileLogo` |
| T-LH-002 | Emit `v4`; round-trip metadata and distinguish present `dry_run: true` from omitted `dry_run`. | `TestGenerateLockMetadata`, `TestLockMetadataDryRunRoundTrip` |
| T-LH-003 | Normalize the manifest inventory and keep required empty collections in the emitted JSON. | `TestNewGHAWManifest`, `TestGHAWManifestMCPServersAlwaysSerialized`, `TestCompilerMarkdownMetadataOmitsEmptyProjections` |
| T-LH-004 | Round-trip gateway declarations; escape expression openers on the wire without changing decoded content. | `TestWebhookManifestCompilation`, `TestSecurityModelDetectionPolicyManifest` |
| T-LH-005 | Reuse header values through escaped JSON Pointers and extend colliding source hash prefixes. | `TestCompilerMarkdownMetadataReusesHeaderFields`, `TestCompilerMarkdownMetadataReferencePointers`, `TestCompilerMarkdownMetadataExtendsCollidingHashPrefixes` |
| T-LH-006 | Accept legacy and supported metadata, reject unsupported metadata versions at the compatibility gate, and distinguish an absent manifest from a matched invalid JSON payload. | `TestValidateLockSchemaCompatibility`, `TestExtractGHAWManifestFromLockFile`, `actions/setup/js/lock_file_headers.test.cjs` |

This format describes a static artifact, not a stateful exchange. Compiler and reader tests exercise serialization and parsing directly.

## Appendices

### Appendix A: Example (informative)

```yaml
# gh-aw-metadata: {"schema_version":"v4","frontmatter_hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","agent_id":"copilot"}
# gh-aw-manifest: {"version":1,"secrets":[],"actions":[],"mcp_servers":[],"threat_detection":{"mode":"disabled"},"admission":false,"agent_metadata":{}}
# This file was automatically generated by gh-aw. DO NOT EDIT.
```

For an artifact whose source hash starts with `bbbbbbbbbbbbbbbbbbbb` and whose value is `{"engine":"copilot","label":"nightly"}`, the manifest can store `{"label":"nightly"}` at `agent_metadata.bbbbbbbbbbbbbbbbbbbb` and `{"/engine":"/metadata/agent_id"}` at `metadata_refs["artifact:bbbbbbbbbbbbbbbbbbbb"]`. Resolving the reference restores the omitted `engine` member.

### Appendix B: Security considerations (informative)

The comments are neither signatures nor authorization grants. A digest used for staleness checking does not establish provenance. Readers making a security decision need the trusted revision and validation appropriate to that decision. Inventory entries expose identifiers and policy settings, so the manifest is not a place to store credentials or script source. Treat decoded strings as data even when they contain expression syntax.

## References

### Normative references

- [RFC 2119: Requirement levels](https://www.rfc-editor.org/rfc/rfc2119)
- [RFC 8259: JSON](https://www.rfc-editor.org/rfc/rfc8259)
- [RFC 6901: JSON Pointer](https://www.rfc-editor.org/rfc/rfc6901)
- [Frontmatter Hash Specification](/gh-aw/specs/frontmatter-hash-specification/)
- [Webhook Gateway Specification](/gh-aw/specs/webhook-gateway-specification/)

### Informative references

- [Workflow structure](/gh-aw/reference/workflow-structure/#lock-file-header)
- [Safe Update Specification](/gh-aw/specs/safe-update-specification/)
- Compiler and reader sources: `pkg/workflow/compiler_yaml_header.go`, `pkg/workflow/lock_schema.go`, `pkg/workflow/lockmanifest/manifest.go`, and `actions/setup/js/lock_file_headers.cjs`.

## Change Log

### Version 1.0.0 (Working Draft)

- Documented the existing lock metadata (`v4`) and manifest (`1`) formats, including their framing, field semantics, and legacy reader behavior.
