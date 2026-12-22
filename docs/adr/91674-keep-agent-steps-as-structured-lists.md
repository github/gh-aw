# ADR-91674: Keep agent steps as structured lists until the lock file is written

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91674, issue #91662

## Context

The compiler merged agent steps into YAML text. Checks and job writers then
parsed that text independently. By then, a malformed imported step was hard
to trace back to its file and position.

## Decision

Prepare each source separately, including validation, sandboxed run expansion
and indexing. Merge `pre-steps`, `steps`, `pre-agent-steps` and `post-steps`
as lists of step maps. A nil list means absent; a non-nil empty list means
the author declared the section.

Checks and job writers share these lists. During job construction the compiler
places the private sandbox installer, assigns checkout IDs and adds proxy
settings without changing the merged steps. Only the writer emits YAML.
Engine prerequisites and custom jobs keep their own representations.

## Alternatives considered

Reparsing YAML in each check repeats work. Caching parsed steps beside YAML
would leave two representations that could disagree.

## Consequences

Diagnostics can identify the source file and section. Go callers that used
YAML strings must now pass structured steps. The writer must preserve existing
lock files byte for byte, including action pin comments, field order, quoting
and multiline script endings.

Drafted by the Design Decision Gate and reviewed by the PR author.
