# ADR-92658: Pass Remaining Checks Only What They Need

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92658, issue #92654

## Context

Many checks received a compiler or a build even when they only read one setting or emitted a warning. Tests had to construct unrelated state. One warning even built a temporary workflow to inspect detector authentication.

## Decision

Pass the section, settings and reporting or file services each check uses. For example, the install script check takes the install flag, strict mode and a reporter. The authentication warning reads the detector configuration directly. Keep checks that compare sections on the workflow, and leave engine-run decisions with their existing owners. Preserve the order of checks and replay deferred lint diagnostics through the accepting worker's parent reporter.

## Alternatives Considered

1. **Keep the existing receivers.** This avoids changing callers but hides which state a check can read or change.
2. **Move validation to a new package.** That would move the same dependencies across a package boundary without reducing them.

## Consequences

Callers now select the inputs, so changes to a check's dependencies require updating callers. Tests can supply individual settings and checks cannot reach unrelated build state. Generated workflows and diagnostics must stay unchanged.

Reviewed by the PR author.
