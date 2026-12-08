# ADR-85798: Keep Learned Routing History Across Tier and Learning Edits

**Date**: 2026-12-08
**Status**: Draft
**Deciders**: rabeckett (PR author), pending review
**Related**: [Issue #85786](https://github.com/github/gh-aw/issues/85786), [PR #85798](https://github.com/github/gh-aw/pull/85798), [ADR-80583](80583-adaptive-routing-observe-history.md), [ADR-85626](85626-simplify-adaptive-routing-history.md)

## Context

Adaptive routing identifies a workflow's definition with `GH_AW_ROUTING_GENERATION`, which is built as `FrontmatterHash:BodyHash`. Changing the generation starts a new routing generation. On a new generation, earlier failures are forgiven for the incumbent and for challengers whose newest counted outcome succeeded, non-incumbents whose newest counted outcome failed have their win/loss record cleared, and test budgets reset.

The frontmatter hash covers the whole frontmatter. Editing only a routing setting therefore starts a new generation even though the task has not changed. The affected settings are:

- the routing tier: `model: router`, `router/economy`, `router/balanced`, `router/robust`, `engine.model: router/*`, and the legacy `engine.model-routing` goal and mode;
- `model-routing.learning` (`observe`, `true`, `false`, or inherited).

In that case a maintainer who upgrades `router/economy` to `router/balanced` discards the learned evidence for the same task. Models that already failed are re-tested. Issue #85786 reports this behavior.

Forces:

- Tier and learning settings choose how routing runs. They do not change the task the workflow performs.
- Instructions, tools, permissions, safe outputs, engine, imports, and model allow or block lists (`model-routing.allowed-models`, `models.allowed`, `models.blocked`) must keep starting a new generation.
- The PR does not measure whether a tier change alters the candidate pool or cost profile. This is an open question, not a settled fact.

## Decision

Compute a separate routing-generation frontmatter hash, `ComputeRoutingFrontmatterHash` in `pkg/parser/routing_frontmatter_hash.go`. It is computed only when routing learning is enabled (`RoutingLearningMode != ""`). Before hashing, it strips only these routing-only keys:

- `model` when it is exactly `router`, `router/economy`, `router/balanced`, or `router/robust`;
- `model-routing.learning`;
- `engine.model` when it is an exact router value;
- `engine.model-routing.goal` and `engine.model-routing.mode`.

Everything else stays in the hash: the normalized frontmatter, the import graph (imported file list, imported frontmatters, and imported bodies), template expressions or the full body when inlined, and the allow and block lists.

`GH_AW_ROUTING_GENERATION` becomes `RoutingFrontmatterHash:BodyHash` in the routing pre-step, the history writer, and the routing judge. The general `FrontmatterHash` is unchanged and still drives lock-file freshness. `gh aw routing reset <workflow>` remains the manual way to clear history.

## Alternatives Considered

1. **Keep the full frontmatter hash and rely on `gh aw routing reset`.** This needs no new parser path. However, every tier or learning change then requires a manual reset, which discards failure history and test budgets for the same task. This is the status quo that the PR and issue #85786 aim to change.
2. **Hash an explicit allowlist of task-defining fields** (instructions, engine, tools, permissions, safe outputs, network rules, imports), as issue #85786 proposes. The chosen approach is a denylist of known routing keys. Rationale inferred from the code, not stated in the PR: an allowlist silently omits any new configuration key from the generation, whereas the denylist keeps every unrecognized key in the hash by default.

## Consequences

Positive:

- Tier-only and learning-only edits keep learned failure history and challenger test budgets. Models that already failed are not re-tested on the same task, which is the example in PR #85798.
- Unknown or new frontmatter keys still change the generation, because only named routing keys are stripped.
- Routing-only edits no longer need a manual `gh aw routing reset`.

Negative:

- Evidence recorded under the old tier carries into the new tier. If a tier change alters the candidate pool, the carried-over evidence may not describe the new pool. This is not measured in the PR.
- The change adds a second frontmatter hash computation with its own normalization and parsing path in `routing_frontmatter_hash.go`. It also adds a compile-time error path when the routing hash cannot be computed.
- The `GH_AW_ROUTING_GENERATION` value changes in the compiled lock files for every workflow with routing learning enabled. The PR touches 16 `.lock.yml` files, each by 3 lines.
