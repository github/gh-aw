# ADR-92645: Build Safe Output and Work Queue Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92645, issue #92579

## Context

Safe output and work queue jobs hold write access. Building their steps as YAML text made it hard to check which credential a step used. It could also truncate an author value like `release #2: ready` at the comment marker.

## Decision

Build generated steps from named fields and keep authored steps as pinned mappings. The shared renderer handles quoting. Keep the original rendered fragments as inputs to authorization decisions, including their order and line endings.

## Alternatives Considered

1. **Keep YAML text and add quoting or escaping helpers.** This fixes one value at a time, such as the comment-marker truncation. It still leaves each builder responsible for YAML structure, so a reviewer has to read indentation to see which token a step uses.
2. **Convert all jobs in one change.** Converting one job family at a time makes changes in generated workflows easier to isolate.

## Consequences

**Positive**

- Tokens, settings, artifact names, and queue steps are named fields, so a check can read which token a step uses without parsing text.
- The renderer handles quoting, so values such as `release #2: ready` are no longer cut at comment markers.
- Builders declare narrower inputs, which makes their dependencies explicit.

**Negative**

- Inline script setup remains text because authors can use Actions expressions that generated scripts reject. Shared redaction and recovery steps also retain their existing rendering.
- Authorized jobs must still render the pinned mappings for the authorization digest as well as for the final workflow.

Drafted by the Design Decision Gate and reviewed by the PR author.
