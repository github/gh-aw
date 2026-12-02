// Package bom exports deterministic CycloneDX 1.7 workflow inventories.
//
// Export records evidence supplied by its caller. It does not discover
// dependencies, verify observations, resolve versions, or assert completeness.
// Both SBOMs and observed BOMs (OBOMs) have incomplete compositions. The root
// dependency entry lists known inventory items only; no transitive or leaf
// dependency relationships are inferred. Missing inventory and absent versions
// are explicit gh-aw:missing properties.
//
// Components use official CycloneDX types. Services use the native services and
// endpoints fields. Only HTTP(S) origins (scheme and host) are retained:
// endpoint credentials, paths, queries, and fragments are removed. Callers must
// still exclude secrets from names, properties, and other supplied evidence.
//
// Entry properties are prefixed with gh-aw: unless already namespaced that way.
// gh-aw:state and gh-aw:kind preserve evidence state and inventory category.
// Services lack native hashes, so supplied service hashes are retained as
// gh-aw:hash:<algorithm> properties. Exact canonical duplicate entries collapse;
// different states or evidence produce distinct entries, not an inferred merge.
//
// The root application's native SHA-256 hash binds exact lock bytes, and its
// gh-aw:workflow-hash property records the compiler workflow hash. SBOMs require
// the lock hash. An OBOM may omit an unavailable lock hash with an explicit
// Missing explanation, but cannot pass CheckBinding. An external BOM-Link stays
// an external reference, never a serial or local reference.
//
// Stable content references and a UUID v5 serial are derived from normalized,
// sorted evidence. They are identifiers, not signatures or authenticity proofs.
// Export has no clock, filesystem, or network dependency. Validate embeds the
// official CycloneDX specification repository's 1.7 schemas unchanged, including
// SPDX, JSF, and cryptography references. Their Apache-2.0 license is retained in
// schema/LICENSE. Upstream: https://github.com/CycloneDX/specification/tree/1.7/schema.
package bom
