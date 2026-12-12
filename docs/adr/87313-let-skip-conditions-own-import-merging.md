# ADR-87313: Let Skip Conditions Own Import Merging

**Date**: 2026-12-11\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [ADR-87097](./87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [Issue #87302](https://github.com/github/gh-aw/issues/87302), [PR #87313](https://github.com/github/gh-aw/pull/87313)

## Context

ADR-87097 introduced feature slices but deferred moving skip-condition import merging out of the import resolver. The resolver still assembled skip-specific results and the compiler patched imported search gates into the trigger settings. That split made it difficult to tell which code owned import precedence.

## Decision

- Record each imported frontmatter and its source path in breadth-first extraction order, after import-schema defaults and `with:` substitution. This is the order used to extract settings, not the dependency order used for routing hashes.
- Resolve settings-only slices before environment merging through direct adapter calls. The skip-condition adapter decodes each imported `on` mapping through the same slice decoder used for the main workflow. The slice merges the typed values using the main trigger shape and existing precedence. Non-mapping `on` metadata in imports is ignored; malformed skip entries in mappings now fail compilation with the import path instead of being silently ignored.
- Until the trigger renderer is migrated in Stage 8, copy resolved search gates into caller-owned render maps solely to preserve the trigger comments. These maps do not modify authored or parsed frontmatter and never feed a decoder. Event-safety checks use the typed result to retain their existing handling of inherited search gates.

## Alternatives Considered

- **Keep feature-specific results on the import resolver.** This would preserve two owners for skip conditions and give later slices no common way to access imported settings.
- **Remove the trigger comments or rewrite the renderer now.** Either would expand the change or alter compiled output. The temporary rendering adapter keeps that work separate.

## Consequences

- Later slices can reuse the ordered inputs without adding per-feature import results. Slice packages still do not depend on the compiler or parser.
- Valid repository workflows retain their compiled output. Workflows importing malformed skip settings now receive an actionable error.
- The display-only adapter stays until Stage 8; it is not a second source of settings.

---

*Reviewed by the PR author.*
