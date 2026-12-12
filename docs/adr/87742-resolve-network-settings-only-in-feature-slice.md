# ADR-87742: Resolve network settings only in the network slice

- **Status:** Accepted
- **Date:** 2026-12-12
- **Deciders:** rabeckett (PR author)

## Context

The compiler and typed frontmatter parser decoded the same network settings separately. The import resolver also serialized merged network settings for the compiler to decode again. These parallel paths made it harder to preserve precedence and validation consistently.

## Decision

A standalone network feature slice owns decoding, ordered import merging, and validation. The compiler supplies policy inputs and preserves existing defaults, strict-mode checks, and import behavior. The slice does not perform I/O or read other features' settings.

For this migration, the compiler still populates the legacy fields used by firewall and domain readers. Moving those readers to the slice and removing the compatibility fields is a separate change.

## Alternatives Considered

- Keep decoding in the compiler and import resolver. This preserves existing call sites but leaves more than one owner for the same settings.
- Move all downstream readers in the same change. This removes compatibility fields sooner but makes it harder to review the settings migration independently of runtime consumers.

## Consequences

The slice can test network settings independently, and the import resolver no longer needs a network-specific merge field. Until the reader migration, the compiler must keep the slice and the legacy fields consistent, including when it adds an observability endpoint to the allowlist.

Reviewed by the PR author.
