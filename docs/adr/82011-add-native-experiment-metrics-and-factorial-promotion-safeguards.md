# ADR-82011: Add native experiment metrics and factorial promotion safeguards

**Status:** Draft
**Date:** 2026-11-28
**Deciders:** pelikhan (PR author)
**PR:** [#82011](https://github.com/github/gh-aw/pull/82011)
**Linked issue:** Not referenced in the PR body

## Context

`gh aw experiments analyze` resolved experiment metric observations only from grader, eval, and adoption sources (`loadMetricObservationSetsForAnalysis` in `pkg/cli/experiments_command.go`). Run-level measurements such as AI credits, token counts, run duration, and run success had no built-in resolution path, so experiments that named them as `aic`, `run_duration_ms`, `token_count_per_run`, or `run_success_rate` could not be analyzed from run metadata alone.

Simultaneous experiments were a second gap. The experiments specification (§12) stated that the core decision engine did not consume interaction diagnostics. The daily report set a presentation-level `report_action: EXTEND` with `interaction_underpowered` when factorial cells were sparse, but the structured core decision could still return `PROMOTE` for an analysis whose assignment cells were below `min_samples`.

Forces in play:

- Missing evidence must not be treated as zero, or guardrails and secondary metrics pass silently.
- The structured decision (`--json`, the stated automation boundary) and the daily report should agree.
- Promotion recommendations must stay conservative when factorial cell coverage is low.

## Decision

1. **Native run metrics.** The analyzer resolves `aic`/`ai_credits_total`, `input_token_count`, `token_count_per_run`, `run_duration_ms`, and `run_success_rate`/`success_rate` from GitHub Actions run metadata and usage artifacts. The loader is `loadNativeMetricObservationSetsForAnalysis`, and the implementation is in `pkg/cli/experiments_native_metrics.go`. Incomplete runs and missing evidence are excluded, not treated as zero.
2. **No inferred workflow-specific metrics.** `empty_output_rate` and `discussion_engagement_score` require a declared eval or grader observation source. The analyzer does not derive them from missing artifacts.
3. **Factorial coverage in the core decision.** For each pair of simultaneous experiments, `applyExperimentInteractions` (`pkg/cli/experiments_interactions.go`) builds the full Cartesian product of assignment cells, including zero-count cells. A cell is sparse when its count is below the larger `min_samples` of the pair. `DecideExperiment` (`pkg/cli/experiments_decision.go`) returns `EXTEND` with reason code `interaction_underpowered` instead of `PROMOTE` when any cell is sparse. `REJECT`, `INCONCLUSIVE`, and existing `EXTEND` outcomes are unchanged.
4. **Diagnostic p-value.** `interaction_p_value` is the Pearson chi-square test of independence between the two assignment factors. It reports assignment dependence. It is not an outcome-level treatment-interaction test.

## Alternatives Considered

1. **Keep the interaction hold presentation-level.** Leave the core engine unaware of cell coverage and let only the daily report downgrade to `EXTEND`. Rejected: structured output, which automation reads, could still report `PROMOTE` for a sparse analysis. The spec change in this PR removes that split.
2. **Derive `empty_output_rate` and `discussion_engagement_score` from missing artifacts.** For example, count a run with no output as empty. Rejected: absent evidence would become a measured value, which the PR's source-boundary rules forbid.
3. **Test outcome-level interaction.** Model whether the two experiments interact on the measured outcome, for example with an interaction term. Not part of this PR. The docs state that the reported p-value does not test outcome-level interaction, so that question stays open.

## Consequences

**Positive**

- Experiments that use run-level metrics (credits, tokens, duration, success) no longer need a custom eval or grader to produce those observations.
- Missing native evidence is reported as unavailable or leads to `EXTEND`, not to a zero value.
- The structured decision and the daily report agree: a sparse interaction cell yields `EXTEND` with `interaction_underpowered` in both.

**Negative**

- Promotion becomes more conservative. A significant improvement in a simultaneous-experiment analysis is held at `EXTEND` until every factorial cell reaches its sample threshold.
- `interaction_underpowered` is now a core `reason_code`. Consumers that enumerate reason codes must handle the new value.
- Workflows that rely on `empty_output_rate` or `discussion_engagement_score` without a declared eval or grader source will not resolve those metrics. The PR does not state whether the older names `duration_ms` and `discussion_word_count` are still accepted; this is unknown from the PR evidence.
- The interaction p-value can be misread as an outcome-interaction test. Reports and docs must keep stating that it tests assignment independence only.
- Mark unknown: the PR does not describe a migration path for existing experiment configs that use the removed example metric names.
