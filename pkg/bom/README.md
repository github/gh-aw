# bom Package

> Deterministic CycloneDX 1.7 workflow inventories and binding validation.

## Overview

The `bom` package exports supplied workflow inventory evidence as CycloneDX 1.7
JSON. It does not discover dependencies, resolve mutable references, infer
versions, or claim that an inventory is complete. Its embedded schemas are
validated offline.

## Public API

### Types

| Type | Description |
|------|-------------|
| `Input` | Inventory name and kind, lock and workflow hashes, compiler version, run ID, optional external BOM-Link, entries, and missing-evidence explanations. `Kind` must be `sbom` or `obom`. |
| `Entry` | One supplied component or service, with its CycloneDX type, name, optional version, `declared`, `observed`, or `unresolved` state, inventory kind, properties, hashes, and (for services) endpoints. |

### Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `Export` | `func Export(in Input) ([]byte, error)` | Produces schema-validated CycloneDX 1.7 JSON. Equivalent inputs produce identical bytes; entries and evidence are not inferred. |
| `LockHash` | `func LockHash(lock []byte) string` | Returns the lowercase SHA-256 digest of the exact supplied lock bytes. |
| `Validate` | `func Validate(data []byte) error` | Validates one JSON document against the embedded CycloneDX 1.7 schemas and requires `specVersion` to be `1.7`. It does not prove inventory completeness or authenticity. |
| `SerialNumber` | `func SerialNumber(data []byte) (string, error)` | Validates the document and returns its canonical UUID URN serial number. |
| `CheckBinding` | `func CheckBinding(data, lock []byte, workflowHash string) error` | Verifies that an SBOM's root component binds the exact lock bytes and supplied workflow hash. It rejects OBOMs and is not a signature or authenticity check. |

## Inventory and determinism

Both SBOMs and observed BOMs (OBOMs) have incomplete compositions. An OBOM
without a lock digest must include a `Missing` explanation, but it cannot pass
`CheckBinding`. Components and services use stable content references, and the
document serial is a deterministic UUID v5 derived from normalized evidence.
These identifiers are not signatures. Service endpoint paths, queries,
fragments, and credentials are removed; callers must still exclude secrets from
names and properties.

The official CycloneDX 1.7 schemas are embedded unchanged under `schema/` with
their upstream license in `schema/LICENSE`.

## Source Synchronization

Reviewed against the package source on 2026-12-03; this specification covers all
seven exported package-level types and functions.

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
