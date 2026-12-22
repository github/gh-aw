# ADR-91668: Keep a Job's Generated Steps Private

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91668, issue #91664, ADR-91647 (choose the default GitHub token after step placement)

## Context

The job exposed its generated YAML as a slice. Any compiler pass could change a fragment without updating the positions of reserved slots, generated checkouts or token fields. Even making the slice private to the compiler package would leave all those passes able to edit it.

## Decision

Hold a job's generated steps in `pkg/workflow/jobsteps`. `jobsteps.List` is the only owner of ordered step fragments and reserved slots.

- Builders append steps and reserve named positions. The list updates all affected positions on insertion. Permission decisions stay with the builder and job manager. For example, a telemetry sign-in step and its OIDC requirement travel together.
- The list decodes the legacy sequence as a whole so YAML aliases can cross slots. The graph receives the original ID value, if present, at each legacy position, interleaved with typed steps. The graph still owns ID validation and reference order.
- The list supplies duplicate names, token use order, redaction inputs and dry-run output references. In particular, dry-run placeholders cannot rely on reflection to discover expressions in private fields.

## Alternatives Considered

Returning a copy of the slice would prevent accidental mutation but still let callers search for display names. Replacing all fragments with a new typed format would also change how existing YAML is rendered. Neither is needed to protect placement.

## Consequences

New checks must request the facts they need rather than access stored YAML. The package cannot import the parser or feature settings. The existing renderer, Windows adaptation and final workflow checks remain in place.

Drafted by the Design Decision Gate and reviewed by the PR author.
