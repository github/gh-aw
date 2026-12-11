# detector Package

> Evaluates streams of numerical observations independently of their source and storage.

## Public API

`Detector` defines `Observe`, `Evaluate`, `Snapshot`, and `Restore` for a single stream. `Mergeable` extends it with `Merge` for snapshots of disjoint shards of the same configured stream. Evaluation and snapshots do not mutate state; failed observations, restores, and merges leave state unchanged.

An `Observation` contains a `Cohort` (`Baseline` or `Current`) and a value; a nil value records a missing observation. `Evaluation` contains a `Status` (`Insufficient`, `Clear`, or `Detected`) and detector-specific evidence.

`NewThreshold(ThresholdConfig)` constructs a `Threshold`, which implements `Mergeable`. Its configuration selects a `Mode`, a `Direction` (`Above` or `Below`), a finite threshold, and a minimum sample count from 1 to 2^53−1:

| Mode | Comparison |
|------|------------|
| `Absolute` | Current mean against the threshold; baseline observations are rejected. |
| `Relative` | Direction-adjusted difference between current and baseline means, divided by the absolute baseline mean, against a nonnegative threshold. |
| `Confidence` | A bounded, time-uniform lower confidence bound on the direction-adjusted mean difference against a nonnegative minimum effect. Requires `Bounds` with positive finite width and `Alpha` in (0, 1). |

Bounds and alpha are only permitted in confidence mode. Non-missing observations must be finite and, when configured, within the inclusive bounds. Detection uses a strict comparison: equality does not trigger it. Both cohorts need the minimum number of non-missing samples in relative and confidence modes; absolute mode requires only current samples. A zero baseline in relative mode or an unrepresentable score also yields insufficient data.

`ThresholdEvidence` contains `CohortSummary` values for current and baseline (count, missing count, and optional mean), an optional score and confidence lower bound, and an optional reason for insufficient data.

## State

`Threshold.Snapshot` emits version 1 JSON containing its configuration and cohort moments. `Restore` replaces state; `Merge` combines it with a disjoint shard. Both reject snapshots over 4096 bytes, malformed or trailing data, invalid cohort state, and mismatched versions, kinds, or configurations. Each cohort is limited to 2^53−1 total observations, including missing values.

## Dependencies

The package uses only the Go standard library. The threshold conformance tests also use the shared fixture in `specs/graders/threshold-detector-v1.json`.
