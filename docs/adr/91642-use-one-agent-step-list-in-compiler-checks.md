# ADR-91642: Use One Agent Step List In Compiler Checks

**Date**: 2026-12-22\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91642, issue #91637

## Context

Compiler checks inspect the steps that run in the agent job. Those steps come from four top-level frontmatter sections (`pre-steps`, `steps`, `pre-agent-steps`, `post-steps`) and from two built-in job hooks (`jobs.agent.setup-steps`, `jobs.agent.pre-steps`).

Several checks kept separate lists of sections. The lists had drifted: the Pi engine's lazy system prompt rejected custom `pre-steps` and `steps`, but accepted the same step under `jobs.agent.pre-steps`.

Checks before imports merge and changes to checkout replay are out of scope.

## Decision

Make the workflow model the single source of agent steps for compiler checks, through two accessors:

- `AgentJobSteps()` returns every agent-job step in order: `jobs.agent.setup-steps`, `jobs.agent.pre-steps`, `pre-steps`, `steps`, `pre-agent-steps`, and `post-steps`. It flattens nested `parallel:` steps.
- `AgentStepSections()` lists declared sections by path, including empty job hooks. Top-level sections retain their YAML for consumers that preserve comments.

Use the step reader for individual actions and scripts. Use the section view for declaration checks and explain any exclusions at the call site.

## Alternatives Considered

1. **Keep per-check section lists and add tests to each check (status quo).** Rejected. This is the drift described in #91637. Each new section still needs edits in every check, and a gap in one check stays silent until someone notices.
2. **One unfiltered step list for every check, with no selection.** Rejected for checks that must exclude sections. Dry-run restrictions and detection replay depend on a subset of sections. An unfiltered list would push each caller to re-derive its exclusions. The chosen design keeps both the full list and the section view, so exclusions stay visible at the caller.

## Consequences

**Positive**

- A new agent step section is added in one place, and every check that covers all steps sees it.
- The pi lazy-prompt check now rejects `jobs.agent.setup-steps` and `jobs.agent.pre-steps` with the same message as top-level custom steps. New test cases cover this.
- Permission inference from `run` scripts now reads `run` steps nested under `parallel:`. The removed `extractRunScriptsFromSectionYAML` read only top-level list items.
- Detection checkout replay is unchanged, because that check still uses only top-level sections.

**Trade-offs**

The step reader still parses top-level YAML on each call. Callers must propagate malformed section errors rather than treating unreadable scripts as absent. The declaration view avoids parsing when only the presence of a section matters.

Reviewed by the PR author.
