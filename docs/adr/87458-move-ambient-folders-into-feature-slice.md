# ADR-87458: Move `ambient-folders` into a Feature Slice

**Date:** 2026-12-12
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** #87458
**Related Issue:** #87454 (closed by this PR)

## Context

The import resolver previously collected a separate list of ambient folders, and the compiler decoded and merged the setting again before storing the result on workflow data. Both activation and agent output depend on the resolved list. Issue #87454 uses this cross-job setting to demonstrate the feature-slice pattern.

## Decision

The ambient-folders slice owns decoding, path validation, normalization, and merging. Its compiler adapter passes in the main setting and decodes each imported setting from the ordered frontmatters. A malformed imported setting is a compile error attributed to its import path.

The resolved list preserves breadth-first import order followed by the main workflow, keeping the first occurrence of each folder. The adapter exposes that result to the activation and agent consumers. The slice does not perform I/O or depend on the compiler or import parser. There is no new syntax or dry-run rule.

## Alternatives Considered

- Keep the dedicated import result and compiler extractor. This requires fewer changes but leaves decoding and merge ownership split.
- Move validation into the slice but keep import merging in the parser. This makes path checks reusable but preserves the separate merge result and prevents the adapter from using the same decoder for main and imported settings.

## Consequences

- Activation bundling and checkout, agent restoration, and prompt generation use the same resolved folder list.
- Malformed imported entries are rejected at the decoder rather than being silently dropped during import extraction.
- Slice tests cover validation and merge order. Workflow drift and Wasm golden checks guard compiled output for valid workflows.

Reviewed by the PR author.
