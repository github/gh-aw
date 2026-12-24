# ADR-92445: Make workflow checks read-only

**Date**: 2026-12-24
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: #92445 (fixes #92442)

## Context

Some checks supplied values that later steps needed. For example, checking a
queue worker set its run name. A program can also change a parsed workflow or
compile it against a different repository. Parsing alone cannot supply the
final settings for those builds.

## Decision

Prepare the build's private workflow before running `validateWorkflowData`.
Resolve queue policy, continuation targets, checkout paths, action mode and
skill and plugin references for that build. Keep the checks that reject
invalid inputs in their respective resolvers or read-only validators.

For custom safe jobs, compare normalized dependency names during validation
and emit normalized names when building the job. Keep the authored list intact.

## Alternatives Considered

- Resolving everything at parse time would miss later edits and repository changes.
- Running checks on a disposable copy would discard the settings needed for
  rendering and leave the order of checks significant.

## Consequences

Repeating checks does not change the workflow. Preparation can surface a
different error first when several inputs are invalid. The checks and their
messages stay the same. All 384 repository workflows compiled without lock
file changes.

Reviewed by the PR author.
