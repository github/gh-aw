# ADR-90190: Gate Workflow Skills on Experiment Assignments and Record Runtime Skill Evidence

**Date**: 2026-12-18\
**Status**: Draft\
**Deciders**: pelikhan (PR author)\
**Related**: [PR #90190](https://github.com/github/gh-aw/pull/90190)

## Context

Workflows declare skills in frontmatter. The activation job installs every declared skill before the agent runs, so every run receives every declared skill. This prevents experiments that compare a workflow with and without a skill, because the control arm cannot exclude the skill.

Experiment assignments are picked at runtime in the activation job (`pick-experiment`), so the compiler cannot know which skills a given run needs.

Forces:

- The assignment is known only at activation runtime, so a skill cannot be pruned at compile time per variant.
- A disabled declaration must not be staged for eager or on-demand loading.
- A missing or invalid assignment must fail closed rather than default silently.
- Authored conditions must not be evaluated as code by Actions or JavaScript.
- Operators need evidence of effective enablement and actual loads in the unified session (UAS) and AgBOM. That evidence must not change the inventory hash across variants.
- Not established by PR evidence: the runtime cost of the added activation step.

## Decision

1. **Add an optional `skills[].enabled` gate.** Object-form entries accept `enabled` as a boolean or one `${{ ... }}` expression. An omitted value means `true`, so existing workflows keep their behavior.
2. **Accept a restricted grammar and validate it at compile time.** The expression is parsed into a `skills.Condition` tree using `true`, `false`, `==`, `!=`, `!`, `&&`, and `||` over `experiments.<name>` comparisons with a single-quoted variant. The compiler rejects undeclared experiments, unknown variants, and any other reference. The tree is serialized into `GH_AW_SKILL_CONDITIONS`. No authored expression is evaluated as code.
3. **Resolve enablement in activation, after assignment.** The `resolve-skills` step (`resolve_skills.cjs`) reads assignments from `pick-experiment` and emits `skill_N` outputs. Each guarded install step runs only when its output is `'true'`. A missing or invalid assignment throws and fails activation.
4. **Record declarations in the skill inventory.** `skill_inventory.json` gains `declarations` with `skill`, `enabled`, and installed `names`. A name is attributed to a declaration only when the install history digest matches the staged digest.
5. **Emit observed load status to UAS.** A conclusion-phase `agbom.skills` event reports `loadStatus` as `disabled`, `loaded`, `not_loaded`, or `unknown`. `loaded` requires a confirmed skill invocation. `not_loaded` requires a complete, skill-aware Copilot trace. Agent-supplied `agbom.skills` events are dropped.
6. **Export to AgBOM.** Skill components carry `enabled` and `load_status` as runtime observations. These fields stay outside the inventory hash.

## Alternatives Considered

- **Compile one workflow per variant.** Rejected. The assignment is chosen at activation runtime, so the compiler cannot prune skills statically without generating a lock file per variant.
- **Treat installation or staging as evidence of use.** Rejected. Installation alone does not count as a load. Only confirmed skill invocations or successful `skill` tool calls count, so the evidence cannot overstate use.
- **Evaluate authored `${{ }}` expressions directly in step `if:` conditions.** Rejected. It would expose the full expression surface to authors and move validation of unknown experiments and variants from compile time to runtime. The restricted grammar keeps those as compile errors.

## Consequences

Positive:

- A disabled declaration is never staged, so the control arm does not receive the skill.
- Invalid conditions fail compilation with a `skills[N].enabled` error. Missing assignments fail activation rather than defaulting.
- UAS can join `experiment.assignment` with `agbom.skills` for the same run. The inventory hash stays the same across control and treatment cases (covered by `TestExperimentSkillAgBOM`).
- Workflows that omit `enabled` compile and behave as before.

Negative:

- The grammar is narrow. Functions, arbitrary contexts, and non-experiment references are not supported.
- `loadStatus` is often `unknown`. Name collisions, MCP tools named `skill`, unresolved or retried tool calls, and non-Copilot engines all yield `unknown` rather than `not_loaded`.
- The gate controls only the declaration. Independent copies of the same skill from other sources remain available.
- Adds an activation step, a new script, and schema and documentation surface across the compiler, the UAS schema, and the ACS specification.
