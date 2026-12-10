# ADR-86913: Rename Routing Learning to Adaptive Routing

**Date**: 2026-12-10\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #86887](https://github.com/github/gh-aw/issues/86887), [PR #86913](https://github.com/github/gh-aw/pull/86913), [ADR-81142](81142-nest-routing-learning-under-model-routing.md), [ADR-86534](86534-support-trusted-pull-request-routing-learning.md)

## Context

`model-routing.learning` accepted `observe`, `true`, or `false`. The name suggests model training, but routing uses each workflow's recent run outcomes to adjust its model choice. `observe` recorded those outcomes without changing the model choice. Adaptive selection is established, so configuration no longer needs to expose a separate observation mode.

The migration must preserve workflow history and allow active or queued pre-cutover runs to finish. Explicit opt-outs must continue to override the repository default.

## Decision

1. Replace `model-routing.learning` in workflows and ordinary imports, and `model_routing.learning` in `.github/workflows/aw.json`, with boolean `adaptive`. Reject the old keys with migration guidance. `false` disables recording and adaptation without disabling ordinary model routing.
2. Require AWF v0.29.24 or newer and a compatible API proxy image. An explicit opt-in fails compilation when the workflow is ineligible; a repository default skips it without widening permissions or changing its pins.
3. Migrate all 26 repository workflows to `adaptive: true`. The 14 formerly in observe mode begin adapting, and the 12 already adapting continue. Keep the existing `v: 3` history, branch names, and generation hashes.
4. Compile new workflows to use live selection and stop emitting `GH_AW_ROUTING_MODE`. For pre-cutover workflows, keep accepting an explicit `observe` mode and publishing the four old `routing_learning_*` prepare-step output aliases alongside the `adaptive_routing_*` names. Leave the AWF v2 wire contract unchanged.

## Alternatives Considered

- **Keep `learning` or rename it without removing `observe`:** Both retain an operating mode that users no longer need to configure.
- **Accept `learning` as a compatibility alias:** Rejecting the old key gives users one migration path and prevents a removed opt-out from silently inheriting a repository opt-in.
- **Drop runtime compatibility immediately:** Pre-cutover runs would lose the old outputs or the ability to specify observe mode.

## Consequences

Workflows and imports using `learning` must migrate before recompiling. The temporary runtime aliases and observe handling can be removed once pre-cutover runs have drained and floating external dev workflows are recompiled or pinned. Naturally scheduled runs of the promoted workflows will verify active selection without resetting existing histories.

*ADR drafted by the Design Decision Gate and reviewed by the PR author.*
