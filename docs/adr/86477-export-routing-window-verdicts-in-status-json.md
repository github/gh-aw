# ADR-86477: Export Effective Routing Verdicts and Pause State in Routing Status JSON

**Date**: 2026-12-09
**Status**: Draft
**Deciders**: rabeckett (PR author)
**Related**: [Issue #86471](https://github.com/github/gh-aw/issues/86471), [PR #86477](https://github.com/github/gh-aw/pull/86477), [ADR-80583](80583-adaptive-routing-observe-history.md), [ADR-86066](86066-deduplicate-routing-learning-contract-rules.md)

## Context

`gh aw routing status <workflow> --json` returns raw scope aggregates and only the newest 20 raw run lines from the workflow's `memory/adaptive-routing/<workflow>` history branch. It has three gaps:

- It does not filter runs by time.
- It does not classify runs by effective verdict. A counted pass graded `quality: NO` appears only as `outcome: "success"`, and an environment-excused failure is not separated from model losses.
- It reports save-coverage pauses only inside the prose `note` field.

Operators and downstream diagnostic workflows that judge a workflow's recent performance must re-parse the history branch. That risks drifting from the v3 history rules the CLI enforces.

Forces:

- Consumers need a stable, machine-readable contract that uses the CLI's own verdict rules.
- The v3 history format is shared state written by the routing runtime, so changing it affects every routed workflow.
- Existing JSON fields and human-readable output are relied on by scripts.
- History lines carry save-time timestamps, not executing-revision timestamps. Precise time windows cannot be guaranteed from history alone. This is not known to be a problem for the requested use; it is a stated limit.

## Decision

Keep the history format unchanged. Compute the new view inside `gh aw routing status` from the existing `runs.jsonl` lines:

1. Add an optional `--since <RFC3339>` flag, valid only with a workflow argument. Empty or malformed values are rejected. It is a coarse filter on the recorded history timestamp, and the docs say so.
2. In `--json` output on v3 histories, add top-level `mode`, `unexplained_paused`, `save_coverage_pending`, and `latest_selection_reason`. Add a `window` object covering the current generation above `reset_after_run`. It holds window-level and per-pair counts (`runs`, `counted`, `wins`, `losses`, `effective_success_rate`, `excused_environment`, `other_uncounted`) and every matching run record, without the 20-line cap.
3. Classify each run in one place, `classifyRoutingVerdict`:
   - counted and not graded `quality: NO` → `win`
   - counted otherwise → `loss`
   - reducer note `environment_failure` → `excused_environment`
   - everything else → `other_uncounted`

   The reducer's recorded disposition decides excusal. A raw `environment: YES` grade alone does not.
4. Keep existing JSON fields, human-readable output without `--since`, and the `v: 2` upgrade guidance. With `--since`, the human-readable output adds one window summary line.

## Alternatives Considered

1. **Status quo: downstream consumers re-parse `runs.jsonl`.** Rejected. Verdict rules would live outside the CLI and drift when the reducer changes. This is the gap reported in issue #86471.
2. **Store the effective verdict on each run line at save time.** This would make classification trivial for every reader and exact per run. Rejected for this change. It alters the v3 record written by the routing runtime, needs a migration story for existing lines, and touches the save path. It remains a viable follow-up if status-side classification proves costly or diverges.
3. **A new subcommand, such as `gh aw routing window`.** This keeps `status` unchanged but splits the same evidence across two commands. Rejected because the request extends the existing `--json` contract.
4. **A strict time window by executing revision (git commit timestamps or run revisions).** This would make the window exact after tier-only edits. Rejected for now. It requires walking history commits and resolving run revisions, which costs far more I/O. The requested use (activity since a recent change) does not need that precision. Callers that need strict isolation still verify run revisions themselves.

## Consequences

Positive:

- Consumers get one structured contract that applies the CLI's own v3 verdict rules, which reduces script drift.
- The history format, existing JSON fields, and v2 guidance are unchanged, so the change is additive.
- `--since` reuses existing timestamp fields and adds no new storage.

Negative:

- `--since` is coarse. History timestamps reflect save time, so after a tier-only edit a run may be included or excluded relative to its executing revision. This is documented but remains a known limit.
- Verdict rules now live in two places: the reducer's `environment_failure` note and `classifyRoutingVerdict`. A reducer change that is not mirrored in the classifier would silently misclassify runs.
- `records` is uncapped, so `--json` output grows with the number of runs in the current generation.
- The `RoutingRunLine` type and related status types are now exported, which widens the package's exported surface.
