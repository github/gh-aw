# ADR-81991: Propagate per-run ModelRouting through ProcessedRun in logs output

**Status:** Accepted
**Date:** 2026-11-28
**Deciders:** rabeckett (PR author)
**PR:** [#81991](https://github.com/github/gh-aw/pull/81991)
**Linked issue:** #81985 (related: #79102)

## Context

`gh aw logs` builds each run record from `ProcessedRun`. The full per-run routing summary is computed once and persisted:

- `applyRunUsageMetrics` in `pkg/cli/logs_run_analysis.go` computes the full `ModelRoutingSummary` via `analyzeModelRouting` and writes it to `run_summary.json`. `gh aw audit` keeps it through `processedRunFromSummary` in `pkg/cli/audit_run_pipeline.go`.
- `--cached-jsonl` rehydrates runs through `processedRunFromCachedData` in `pkg/cli/logs_cached_json.go`, which reads `RunData.ModelRouting`.

Two conversions dropped the field:

- `buildProcessedRun` in `pkg/cli/logs_orchestrator_filters.go` did not copy `ModelRouting` from `DownloadResult`. `buildLogsData` in `pkg/cli/logs_report.go` therefore saw `nil` for every run and fell back to `applyAwInfoToRunData`. That fallback synthesizes a stub from `aw_info.json` with only `status`, `effective_endpoint`, `selected_endpoint`, empty `labels`, and zeroed costs. `selected_model`, `selected_effort`, `top_choices`, `routed_counts`, `selection_source`, `fallback_reason`, and `observation` were lost.
- `processedRunFromCachedData` also omitted the field. Cached runs were dropped from the cross-run `model_routing` summary when local run directories were absent.

Consumers of `gh aw logs --json` (issue #81985, related #79102) use these per-run choices, costs, and observation outcomes for routing analysis. Downstream `ProcessedRun` consumers (`buildLogsData`, `buildModelRoutingLogsSummary`, `buildAuditComparisonForProcessedRuns`, `buildCachedLogsJSONLRunData`, and `writeLogsAuditFile`) all read `ProcessedRun.ModelRouting`.

## Decision

`ProcessedRun` carries the complete `ModelRoutingSummary` for each run, and both conversion points propagate it unchanged:

1. `buildProcessedRun` sets `ModelRouting` from `DownloadResult`, which already holds the summary produced during run analysis.
2. `processedRunFromCachedData` sets `ModelRouting` from `RunData.ModelRouting`, the value persisted in cached JSONL.

`buildLogsData` and the JSON renderers consume `ProcessedRun.ModelRouting` as-is. The aggregation logic, the `aw_info.json` fallback, `compactLogsData`, and `analyzeModelRouting` are not changed. With this change, `logs --json`, `--format jsonl`, and `--cached-jsonl` emit the same per-run summary that `run_summary.json` and `gh aw audit` already produce. Regression tests cover the summary through `buildProcessedRun`, `processedRunFromCachedData`, `buildLogsData`, and `renderLogsJSONToWriter` in both compact and verbose modes.

## Alternatives Considered

1. **Keep the status quo.** Leave the conversions unchanged so `buildLogsData` uses the `aw_info.json` stub. Rejected: the stub has no labels, costs, selected model, or observation, so every run with routing data is reported with the reduced summary.
2. **Recompute the summary in the report layer.** Have `buildLogsData` re-read `run_summary.json` from each run's local directory. Rejected: `--cached-jsonl` runs may have no local directories, so this would not fix the cached path. It would also duplicate a read already performed during run analysis.
3. **Widen the `aw_info.json` stub.** Have `applyAwInfoToRunData` synthesize more fields. Rejected: the authoritative values (labels, costs, `selected_model`, `top_choices`, `observation`) come from `analyzeModelRouting` during run analysis and are persisted in `run_summary.json`. The stub would still diverge from `run_summary.json` and `gh aw audit`.

## Consequences

**Positive**

- `gh aw logs --json`, `--format jsonl`, and `--cached-jsonl` report the full per-run summary (selected model and effort, top choices, routed counts, costs, selection source, observation), matching `run_summary.json` and `gh aw audit`.
- Cached runs remain in the cross-run `model_routing` aggregate when local run directories are no longer on disk.
- The production change is two field assignments. Aggregation and fallback logic are untouched.

**Negative**

- The same field is copied by hand in `buildProcessedRun` and `processedRunFromCachedData`. A new routing field added to one conversion but not the other reproduces this bug. The regression tests cover `ModelRouting` only.
- `applyAwInfoToRunData` still synthesizes the reduced stub whenever `ModelRouting` is `nil`. Any run whose source lacks a routing value still shows the reduced output.

---
*ADR drafted by the Design Decision Gate and reviewed by the PR author.*
