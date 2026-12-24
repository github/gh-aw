# ADR-92655: Move expressions out of generated scripts

**Date**: 2026-12-24
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**PR**: #92655
**Issue**: #92642

## Context

Actions substitutes expressions before the shell or JavaScript parses a step. A quote in a checkout folder could therefore break the command that fetches additional refs, even though checkout used the right folder.

## Decision

Bind compiler-generated argument values in the step's environment. Read them as quoted shell values or, for the work queue snapshot, through the JavaScript environment. Keep launch-only values out of child process environments. Read existing environment variables directly. Leave compound expressions that depend on the step environment in place because sibling bindings cannot see each other.

Copilot's custom command is the exception to treating a value as data. It remains a trusted shell command, including its quoted arguments. The wrapper forwards the driver's arguments as before.

## Alternatives considered

Escaping values in script source would require predicting their contents before Actions evaluates them. Fixing only checkout would leave the same problem in engine launches and queue summaries.

## Consequences

The next compile updates the affected steps once. The commands receive the same values, except that checkout paths with shell characters now reach Git literally. Author-written scripts, other JavaScript steps and Windows support are outside this decision.

Reviewed by the PR author.
