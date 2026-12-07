# ADR-85626: Simplify Adaptive Routing History

**Date**: 2026-12-07
**Status**: Accepted
**Deciders**: rabeckett (PR author)
**Related**: [Issue #85610](https://github.com/github/gh-aw/issues/85610), [PR #85626](https://github.com/github/gh-aw/pull/85626), [ADR-80583](80583-adaptive-routing-observe-history.md), [ADR-83660](83660-record-routing-judge-answers-on-adaptive-routing-runs.md)

## Context

Adaptive routing used suspensions, probes, workflow holds, and alternating test runs to cope with failures before the routing judge could distinguish poor-quality work from environment failures. History also aged only when the same model ran again. A model that lost incumbency could therefore sit unused with its recent failures at full weight until they expired.

The judge now provides the signals needed to count poor-quality passes as losses and excuse environment failures. Starting with AWF v0.29.24, the selector also checks a model's last counted outcome before making it incumbent.

## Decision

Remove the legacy safeguards and age history by counted outcomes in the same routing scope, regardless of which model ran. Keep the v2 summary and receipt envelopes, but report each model's last counted outcome instead of the retired fields. Check that outcome again when saving an incumbent promotion or resetting its test budget, including after a concurrent save, so an older receipt cannot override newer failure evidence.

Use v3 for persisted state and start fresh rather than migrating v2 history. On the first upgraded run, serve the ordinary pick without exploration and give the judge no v2 comparison history. The first successful save replaces the old state and run log together and fences off lower run numbers. The reset command can also replace v2 state and clear its run log together. After an explicit reset, reconcile gaps from the reset boundary even before the first upgraded run records a workflow generation.

Require AWF v0.29.24 for learning, not for ordinary routing. Older supported AWF pins retain ordinary routing with learning reduced to observe mode.

## Alternatives Considered

1. **Keep the old safeguards alongside the judge and selector.** This retains competing rules for failures and can hold back untested models even when the current alternatives are failing.
2. **Migrate old history in place.** This preserves more evidence, but the old outcome positions are not the new per-scope timeline and the old log includes data shaped by protections we are removing. A clean boundary is easier to reason about than translating those semantics.

## Consequences

- An idle model's past losses fade as its peers produce counted outcomes, and a promising challenger can test on consecutive eligible runs. A model whose last counted outcome failed still cannot be promoted.
- The wire protocol and ordinary routing version floor do not change. Learning with an older AWF pin falls back to observation until the pin is upgraded.
- Learning evidence starts over at cutover. Drain active and queued runs on the old workflow definition before deploying the recompiled workflow; resetting history is not a substitute for draining.

*Reviewed by the PR author.*
