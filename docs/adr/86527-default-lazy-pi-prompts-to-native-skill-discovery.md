# ADR-86527: Default Lazy Pi Prompts to Native Skill Discovery

**Date**: 2026-12-10
**Status**: Draft
**Deciders**: pelikhan (PR author)
**Related**: [PR #86527](https://github.com/github/gh-aw/pull/86527)

## Context

Lazy system prompts for the managed Pi engine (`features.system-prompt: lazy`) were gated on explicit bare mode. `pkg/workflow/system_prompt_features.go` admitted Pi lazy prompts only when `engine.bare` was set, and `actions/setup/js/pi_runtime.cjs` threw `Lazy system prompts require Pi bare mode` otherwise. After the Pi migration, 17 workflows requested lazy system prompts without the isolation that activation requires. Their lock files compiled, but activation failed before Pi started.

Forces:

- Lazy mode must load AW guidance from a verified, read-only path and must not load ambient executable extensions.
- Bare mode disables all ambient discovery, so requiring it for lazy Pi also removes native skill discovery.
- Custom steps, plugins, ambient folders, external skills, sample and detection jobs, and sandbox overrides cannot be verified under the lazy isolation contract. Some workflows need these, so they must stay eager.
- Literal configurations that the isolation cannot support should fail at compile time, not at activation.

## Decision

1. Native skill discovery is the default for managed Pi in eager and lazy modes, including when an Actions expression selects the mode. `engine.bare: true` disables discovery. Workflows that omit `features.system-prompt` remain eager.
2. Lazy Pi uses the isolation `pi-native-skills-awf-docker` (`piLazyNativeSkillsIsolation`). Pi starts with `--no-context-files --no-prompt-templates --no-extensions --no-themes --system-prompt ""`, reads AW guidance from `/gh-aw-runtime/trusted-system-prompt/system-prompt.md`, and `pi_runtime.cjs` verifies the trusted system prompt before Pi starts.
3. `validatePiLazySystemPrompt` rejects literal `features.system-prompt: lazy` configurations that the isolation cannot support. The error names the reason and suggests `eager`. Expressions that resolve to `lazy` without the required isolation fail at activation and do not fall back to eager.
4. Nine affected workflows use the native-skill lazy profile. Eight set `features.system-prompt: eager` explicitly to keep required setup steps or external skills.

## Alternatives Considered

1. **Keep requiring `engine.bare: true` for lazy Pi and add it to each affected workflow.** Rejected because bare mode disables ambient discovery, so these workflows would lose the native skill discovery that this change makes the default.
2. **Fall back to eager when an expression selects lazy without the required isolation.** Rejected because the fallback would change the prompt contract without the author's knowledge. Failing at activation makes the mismatch visible.
3. **Set all 17 affected workflows to eager.** Rejected for the nine workflows that need no setup steps or external skills, because they would give up the lazy prompt profile.

## Consequences

Positive:

- The nine affected workflows can run lazy Pi prompts. The 17 affected lock files now compile to either the eager path or the isolated lazy path.
- Literal incompatible lazy configurations fail at compile time with a reason and a fix, before a run starts.
- The lazy path does not load ambient executable extensions and reads AW guidance from a verified read-only path.

Negative:

- Lazy Pi is narrower. Custom steps, plugins, ambient folders, external skills, sample and detection jobs, sandbox overrides, non-default Pi versions, and engine overrides are rejected for lazy mode, so workflows that use them must stay eager.
- Expression-selected lazy modes that lack isolation fail at activation, so that misconfiguration appears at run time rather than compile time.
- Lazy Pi depends on the exact CLI flags and the `/gh-aw-runtime` read-only mount. A change in Pi or AWF can break activation until the profile is updated.
- Lazy Pi workflows without `engine.bare: true` now see the native skill catalog. The skills visible to them depend on what Pi discovers in the sandbox, so each affected workflow needs review.
