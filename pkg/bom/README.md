# bom Package

> CycloneDX 1.7 workflow SBOMs and native ACS AgBOM operational inventories.

## Overview

The `bom` package exports supplied software dependency evidence as CycloneDX
1.7 and runtime inventories as ACS AgBOM. It does not discover dependencies,
resolve mutable references, infer versions, or assert completeness. Validation
uses embedded schemas offline.

## Public API

### Types

| Type | Description |
|------|-------------|
| `Input` | Inventory name and kind, lock and workflow hashes, compiler version, run ID, optional external BOM-Link, entries, missing-evidence explanations, and an optional compile-time `RAIRecord`. `Kind` must be `sbom`. |
| `Entry` | One supplied component or service, with its CycloneDX type, name, optional version, `declared`, `observed`, or `unresolved` state, inventory kind, properties, hashes, and (for services) endpoints. |
| `RAIRecord` | Versioned shared RAI record for compile-time assessments and runtime posture, with explicit resolved, unresolved, disabled, and not-applicable states. |

### Constants

| Name | Value | Description |
|------|-------|-------------|
| `ACSAgBOMVersion` | `0.1.0` | Version of the ACS Agentic Bill of Materials document format supported by this package. |

### Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `Export` | `func Export(in Input) ([]byte, error)` | Produces schema-validated CycloneDX 1.7 JSON. Equivalent inputs produce identical bytes; entries and evidence are not inferred. |
| `ExportAgBOM` | `func ExportAgBOM(document map[string]any) ([]byte, error)` | Seals and validates a native ACS document; caller supplies stable component array order. |
| `AgBOMDigest` | `func AgBOMDigest(object any) (string, error)` | Hashes an RFC 8785 canonical JSON object with SHA-256. |
| `ValidateAgBOM` | `func ValidateAgBOM(data []byte) error` | Checks the pinned ACS schema and the document hash, when present. |
| `LockHash` | `func LockHash(lock []byte) string` | Returns the lowercase SHA-256 digest of the exact supplied lock bytes. |
| `Validate` | `func Validate(data []byte) error` | Validates one JSON document against the embedded CycloneDX 1.7 schemas and requires `specVersion` to be `1.7`. It does not prove inventory completeness or authenticity. |
| `SerialNumber` | `func SerialNumber(data []byte) (string, error)` | Validates the document and returns its canonical UUID URN serial number. |
| `CheckBinding` | `func CheckBinding(data, lock []byte, workflowHash string) error` | Verifies that an SBOM's root component binds the exact lock bytes and supplied workflow hash. It rejects OBOMs and is not a signature or authenticity check. |
| `RAIRecordFromSBOM` | `func RAIRecordFromSBOM(data []byte) (*RAIRecord, error)` | Reads and validates the optional `gh-aw:rai-assessment` CycloneDX metadata property; returns `nil` when absent in an older SBOM. |

CycloneDX SBOMs serialize the compile-time control posture and advisory Standard
findings as JSON text in the `gh-aw:rai-assessment` metadata property. Runtime
AGBOMs use the `rai` member of `x-gh-aw`, with a `sbom` link to the exact
companion SBOM instead of repeating compile-time findings. The record's own
version is independent of CycloneDX and ACS AgBOM versions. Older artifacts
may lack a record or findings; absence does not mean that controls were disabled.

The internal method `offlineLoader.Load` loads embedded schemas and is excluded
from the public API because its receiver is private.

## Inventory and determinism

SBOMs have incomplete compositions. Components and services use stable content
references, and the document serial is a deterministic UUID v5 derived from normalized evidence.
These identifiers are not signatures. Service endpoint paths, queries,
fragments, and credentials are removed; callers must still exclude secrets from
names and properties.

The official CycloneDX 1.7 schemas are embedded unchanged under `schema/`.
See [the ACS schema pin](acs/README.md) for the AgBOM version and fixture.

## Dependencies

The internal dependency is `pkg/logger`.

## Source Synchronization

Reviewed against the package source on 2026-12-05.

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
