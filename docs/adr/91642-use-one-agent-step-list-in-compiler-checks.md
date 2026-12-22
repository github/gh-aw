# ADR-91642: Use One Agent Step List In Compiler Checks

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91642, issue #91637

## Context

Compiler checks inspect the steps that run in the agent job. Those steps come from four top-level frontmatter sections (`pre-steps`, `steps`, `pre-agent-steps`, `post-steps`) and from two built-in job hooks (`jobs.agent.setup-steps`, `jobs.agent.pre-steps`).

Before this change, each check kept its own hand-written subset of those sections. Adding a section meant editing every check, and the subsets had drifted. The pi engine's lazy system prompt rejected custom `pre-steps` and `steps`, but accepted the same step under `jobs.agent.pre-steps`, as issue #91637 describes. The diff touches nine check sites that each handled sections separately: permission inference, unsafe shell evaluation, dry-run restrictions, split-compile diagnostics, checkout-ref warnings, Azure OIDC readers, drive memory, detection checkout replay, and the pi prompt check.

Checks of authored files before import merge, and the set of checkouts that detection replays, are out of scope (issue non-goals). The PR body states that detection still replays the same checkouts.

## Decision

Make the workflow model the single source of agent steps for compiler checks, through two accessors:

- `AgentJobSteps()` returns every agent-job step in order: `jobs.agent.setup-steps`, `jobs.agent.pre-steps`, `pre-steps`, `steps`, `pre-agent-steps`, and `post-steps`. It flattens nested `parallel:` steps.
- `AgentStepSections()` returns each declared section with its path and raw YAML. It keeps declared but empty job hooks. Checks use it when they need declarations or cover only some sections.

Checks that cover all agent steps call `AgentJobSteps()`. Checks that cover some sections select them from `AgentStepSections()` and explain the exclusion at the call site. No check keeps its own section list.

## Alternatives Considered

1. **Keep per-check section lists and add tests to each check (status quo).** Rejected. This is the drift described in #91637. Each new section still needs edits in every check, and a gap in one check stays silent until someone notices.
2. **One unfiltered step list for every check, with no selection.** Rejected for checks that must exclude sections. Dry-run restrictions and detection replay depend on a subset of sections. An unfiltered list would push each caller to re-derive its exclusions. The chosen design keeps both the full list and the section view, so exclusions stay visible at the caller.

## Consequences

**Positive**

- A new agent step section is added in one place, and every check that covers all steps sees it.
- The pi lazy-prompt check now rejects `jobs.agent.setup-steps` and `jobs.agent.pre-steps` with the same message as top-level custom steps. New test cases cover this.
- Permission inference from `run` scripts now reads `run` steps nested under `parallel:`. The removed `extractRunScriptsFromSectionYAML` read only top-level list items.
- Detection checkout replay is unchanged, because that check still uses only top-level sections.

**Negative or to verify**

- **Results change in checks the issue asked to keep.** Issue #91637 says the token permission check, the unsafe shell evaluation check, and the Azure connector check keep their current results. This diff widens what those checks scan: job-level `setup-steps` and `pre-steps`, and nested `parallel:` steps. Workflows that use those forms may newly fail or need permissions. Not verified against existing workflows in this gate.
- **Drive-memory check skips `jobs.agent`.** The loop over `data.Jobs` now continues on `agent`, and agent steps come from `AgentJobSteps()` instead. This is only safe if `jobs.agent` accepts no other step key, such as `steps`, that the loop used to check. The schema excerpt inspected in this gate listed only `pre-steps` and `setup-steps`. A full schema check is still needed.
- **Bad YAML now fails loudly.** The removed `extractRunScriptsFromSectionYAML` returned nil on a parse error. `AgentJobSteps()` returns the error, so callers must propagate it. Some workflows that compiled before may now fail to compile.
- **Two similar accessor names.** Contributors must pick the right one. The PR updates `.github/skills/developer-internals/SKILL.md` to explain the choice.
