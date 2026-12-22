---
title: Graders Specification
spec: true
description: Deterministic session grading and incremental statistical detection across sessions
sidebar:
  order: 1360
---

# Graders Specification

**Version**: 0.11.0
**Publication Date**: 2026-12-10
**Status**: Draft Specification
**Feature Status**: Experimental

## 1. Introduction

Graders compute deterministic execution metrics without additional model calls.
This specification defines configuration, the in-memory interface, execution
ordering, artifact output, grader-backed experiment metrics, read-only reporting
of recorded operational-value results, and detectors over streams of session measurements.

The key words MUST, MUST NOT, SHOULD, and MAY have the meanings defined by
[RFC 2119](https://www.ietf.org/rfc/rfc2119).

## 2. Grader interface

Built-in and JavaScript graders MUST receive an in-memory
[unified session](/gh-aw/specs/unified-agent-session-specification/), represented
as an array of canonical events with `type`, `data`, and `provenance`.
The caller MAY supply non-executable configuration and shared indexes.

These graders MUST be pure computation. They MUST NOT read files, spawn processes,
access the network, inspect environment variables, or mutate the input.
Identical session and configuration inputs MUST produce identical results.
Legacy preprocessed trace payloads are not accepted by the public interface.

`createSessionLookups(session)` materializes event-type indexes, correlated
tool calls, and concrete execution statistics once for all graders. Internal
trajectory algorithms MAY consume projections derived solely from that session.
They MUST NOT reconstruct missing evidence by reading external artifacts.
A Git commit, checkout, or later GitHub state is not an additional grader input.
External measurement facts MUST already be present in the supplied session.
Historical Git analysis and later lifecycle collection are separate consumers,
not mechanisms for adding facts to an immutable session or regrading it.

Main-agent execution statistics MUST exclude detection and eval usage.
Native tool starts and completions MUST be correlated within their session;
unfinished calls count as failures. Native calls take precedence over duplicate
gateway evidence. Proxy token telemetry takes precedence over aggregate agent
usage to avoid double-counting.

Missing required evidence MUST produce `unavailable`, not fabricated measurements.

## 3. Configuration model

Omitting `graders`, setting it to null, or using `graders: {}` MUST enable the
built-ins in the shared compiler and runtime allowlist. Other registered
built-ins require explicit configuration.

```yaml
graders:
  loops:
    enabled: false
  tool-success-rate:
    threshold: 0.95
  recurrence-determinism: {}
```

Supported per-grader fields are `enabled`, `name`, `description`, `unit`,
`direction`, `threshold`, `min`, `max`, and `config`. These fields carry data
only. Custom IDs MUST additionally declare an inline JavaScript `script`, limited
to 256 KiB. Built-in IDs MUST NOT accept scripts or implementation overrides.
The reserved `operational-value` ID MUST declare restricted JavaScript `script`.
`run` is unsupported for every ID. Unsupported fields and built-in overrides
MUST fail validation, even when disabled.

Disabling a default with `enabled: false` MUST persist through manifest
normalization and replay. Disabling all defaults is valid.

## 4. Built-in graders

The default set MUST exclude graders that require workflow-specific configuration
or reference data. Potentially quadratic trajectory analyses MAY run by default
if their input sizes and combined work are bounded and their combined runtime is
benchmarked on representative and near-limit sessions. Conclusion MUST cap the
recurrence determinism, laminarity, trapping time, and LZ76 scans at 10 million
comparisons each and 20 million across the grading batch. An analysis that
would exceed either limit MUST report `unavailable` rather than a partial
measurement. Conclusion applies the shared budget in manifest order. The
limits also apply to these graders when declared explicitly.
Single-grader CLI execution, including regrade, does not use conclusion's
comparison budget. Reference-dependent results MUST be unavailable when the
unified session does not contain the required evidence.
Potentially quadratic trajectory analyses MUST retain bounded input sizes.
The full registry is documented in the [Graders Reference](/gh-aw/experimental/trace-graders/).
The [grader evidence catalog](/gh-aw/experimental/grader-catalog/) distinguishes
reference-free measurements from proposals that require instrumentation.
Recorded-event coverage MUST name its denominator. It MUST NOT be interpreted
as coverage of operations the recorder did not observe.

The [Lean grader model](https://github.com/github/gh-aw/tree/main/specs/graders/lean)
checks formula equivalence for the original ten dual-runtime execution
graders. It operates on projected evidence; a separate conformance
test runs both implementations on shared unified-session fixtures and checks
their results against Lean. The model does not prove the event projection or
execution of either production runtime for all inputs.

Context research graders MUST distinguish a fully
observed empty population from unavailable evidence. Complete inference,
compaction, history, and task-action coverage are independent assertions.
Task-only inference coverage MUST NOT be used to compute whole-inference
metrics or overhead denominators. Inference counts MUST be cache-inclusive
and each scoped terminal call MUST be counted at most once. Missing,
redacted, or conflicting evidence needed for a measurement MUST NOT be
replaced by an estimate. See the [Context Research Graders reference](/gh-aw/experimental/context-research-graders/).

## 5. Execution and artifacts

The [GraderDelivery TLA+ model](https://github.com/github/gh-aw/blob/main/specs/graders/GraderDelivery.tla)
and [TLC configuration](https://github.com/github/gh-aw/blob/main/specs/graders/GraderDelivery.cfg)
check the one-run handoff from conclusion to the separate graders job and audit.
They check that custom grading waits for published usage, that the combined artifact
preserves built-in results, and that audit can refresh a built-in-only view without
rewriting the conclusion session. The model abstracts grader computation, runner
isolation, and artifact formats.

Built-in grading MUST execute in the **conclusion job**, after agent, detection,
safe-output, experiment, and eval observations have been collected into the
unified session. The caller MUST redact the in-memory session before grading.
Graders MUST NOT run in the agent job or reread raw logs.

Collection, grading, and persistence are separate responsibilities. The
persistence boundary MUST:

1. Compute enabled graders from the collected, redacted event array.
2. Write `usage/graders/grader_manifest.json` and `usage/graders/grader_results.json`.
3. Append `grader.manifest` and `grader.result` events with conclusion provenance.
4. Persist `usage/aw_session.jsonl` and upload the `usage` artifact.

Manifest and result schema version is 2. Results MUST preserve stable grader IDs,
implementation identity, numeric value or null, unit, status, and threshold
outcome. Individual computation failures MUST be recorded as errors and surfaced
in conclusion, not converted into successful scores.

Supported [context research graders](/gh-aw/experimental/context-research-graders/#use-observed-evidence)
MAY opt into `config.evidence-mode: observed`. This MUST use only usable,
explicit session receipts and MUST NOT infer missing observations. Numeric
results MUST use `status: observed` and `passed: null`; observed declarations
MUST NOT set thresholds. Results MUST preserve a distinct observed implementation
identity and `evidence: {mode, interpretation, sampleSize}` in artifacts, full
result events, and offline replay. `mode` is `observed`, `interpretation` is
`lower-bound` or `sample-statistic`, and `sampleSize` counts eligible observations,
not their share of the run. Undefined values MUST remain `unavailable`.

Conclusion MUST NOT receive or execute workflow-provided JavaScript.
Its manifest MAY register custom grader IDs, but MUST NOT contain custom
executable definitions. User-provided conclusion steps MUST be rejected.

Custom JavaScript MUST run only in a separate **graders job**, downstream of a
successful conclusion and its published `usage` artifact. This job MUST use a
fresh hosted runner, read-only repository access, no inherited deployment
environment, and no App, inference, or OIDC credential minting. Work-queue
participants without a published conclusion session MUST reject custom graders.
Authors MUST NOT customize this compiler-owned job.

Each custom JavaScript script MUST receive immutable in-memory session/configuration
snapshots and session-derived lookup helpers, with no host-object bindings.
Ordinary custom IDs MUST be synchronous and return a finite number, null, or a
result object with a finite/null `value`. Reserved `operational-value` MUST use
the same restricted worker and return a nonempty ordered array of unique
`{id,value}` objects with nonempty string IDs and finite numeric or null values.
The first metric MUST supply top-level `operational-value.value`; remaining
metrics MUST become diagnostics. Schema-v2 results and full result-event
projections MUST preserve the complete ordered `metrics` array. Compact profiles
MAY omit per-grader results and MUST NOT be treated as a complete result transport.
Downstream custom results MUST NOT be appended to the already published
conclusion session. File, module, environment,
process, network, clock, randomness, and timer capabilities MUST NOT be exposed.
Separate restricted Node processes MUST bound memory, output, and execution time.
Existing adapter projections, including gh-cao JSONL mapping, MUST continue to
consume the top-level operational-value source and primary value.

### Removed Bash syntax

`graders.operational-value.run` is invalid. Compilers MUST fail with clear
migration guidance to `graders.operational-value.script`, including for disabled
or imported declarations. They MUST NOT ignore or translate Bash automatically.

### Operational-value authority

gh-aw owns producer identity, run-scoped grading, artifacts/events, experiments
consumption, and explicit replay. GitHub is authoritative for later object
disposition; gh-aw projects native delivery, adoption, reversal, and survival
observations separately from run grades. `safe_output.execution` records
handler application, not human adoption.

Workflows in any repository MAY report recorded grades and native lifecycle
evidence through `gh aw value` without a campaign or CAO installation.
githubnext/gh-cao and other consumers MAY schedule collection, retain records,
and derive repository/campaign views; they MUST NOT replace native lifecycle
classification or make campaign membership a prerequisite for reporting.
Workflow-specific measurement contracts remain distinct from collection and
presentation. A run grade, execution success, or merge alone MUST NOT be treated
as longitudinal attributed value. Historical Git and typed-evidence reporting
remain separate report-side analyses, not custom session-grader inputs.

The separate `graders` artifact MUST contain combined built-in and custom
results and data-only metadata, without overwriting built-in outcomes or
replacing the conclusion session. Custom implementation identity MUST include a
source digest. Audit MUST conditionally retrieve this artifact when the usage
manifest registers custom IDs, support workflow-call prefixes, and refresh
cached reports when results appear. Missing optional results MUST preserve
built-in results; actual discovery/download errors MUST be surfaced.

### Read-only operational-value reporting

`gh aw value WORKFLOW` MUST read already exported primary operational-value
grades from `summary.json` under `--logs-dir`, using the existing logs `RunData`
and `GraderResult` fields. Reporting MUST NOT require another evaluator
definition for those recorded results or change the schema-v2 grader artifact.
The [Value Reference](/gh-aw/reference/value/#recorded-grader-results) documents
collection and the additive `run_grades` report section. The
[Operational Value Report Specification](/gh-aw/specs/operational-value-specification/)
defines the outcome-blind measurement contract, follow-up, and attribution boundary.

The report MUST select completed runs by host, repository, exact workflow path,
and the existing creation-time period. Positive run/attempt identity and the
canonical run URL MUST agree. Creation-time selection is a run cohort, not a
reconstruction of grader state at the period cutoff.

Per-run output MUST preserve the primary value, unit, status, and recorded
message/error. An observed zero MUST remain zero. Missing operational-value
results MUST be unavailable; other built-in grades MUST NOT be substituted.
Missing summaries or no matching runs MUST report unavailable coverage.
Matching rows MUST describe a retained subset, never complete run history.
Duplicate selected runs/results, inconsistent statuses/values, malformed
summaries, and conflicting selected-run identities MUST fail explicitly.
Summary inputs MUST be bounded; the current limit is 50 MiB.

Reporting MUST NOT execute or regrade code, fetch artifacts or Git history,
aggregate grades, assign longitudinal attribution, or rewrite sessions,
artifacts, or lifecycle records. Configured Git/typed-evidence measurements
retain their separate input requirements and behavior. Ingestion or reporting
in a Go server MUST NOT introduce execution of workflow-provided JavaScript.
This bridge neither adds a sandbox nor certifies the current restricted
worker as an OS/container security boundary. External lake ingestion and
diagnostic/version-aware aggregation are not implemented by this bridge.

## 6. Local replay

`gh aw graders run` MUST use the same pure built-in calculation and result
contract as conclusion, or the same isolated custom runtime as the graders job.
Native replay MUST preserve the built-in result, including diagnostics and
implementation identity. Definitions without native support MUST fall back to
JavaScript. Offline regrading MUST digest the selected runtime, including
applicable native source, without rewriting the recorded result.
The CLI owns input parsing and optional download of the run's `usage` artifact.
It accepts unified-session JSONL or a JSON event array, not legacy trace payloads
or executable evaluator requests.

When replay uses JavaScript, including `operational-value.script`, the CLI
SHOULD run Node with the permission model, an empty environment, a bounded
execution time, and read access restricted to staged runtime modules. Offline
collection regrading MUST accept restricted operational-value JavaScript and
MUST preserve the same ordered metrics and primary mapping.

## 7. Experiment metric references

Experiment metrics MAY reference `grader:<id>` or `graders.<id>.value`.
The ID MUST resolve to an enabled built-in or custom grader, including automatically enabled
defaults. Unknown, disabled, or empty references MUST fail validation.

`gh aw experiments analyze` reads persisted assignments and grader results.
Only valid numeric results count toward sampling requirements; missing,
unavailable, and failed computations MUST NOT be treated as zero.
Observed results MUST NOT count toward whole-run experiment comparisons.
Direction determines whether higher or lower values are favorable.
Execution quality metrics are not evidence of semantic task correctness.

See the [Experiments Specification](/gh-aw/specs/experiments-specification/).

## 8. Compliance testing

Conforming implementations MUST cover:

- Default activation, explicit opt-ins, and disabling all defaults.
- Rejection of built-in overrides, invalid metric arrays, removed `run`, and unsupported fields.
- Custom source exclusion from conclusion and isolated downstream execution.
- Optional custom-artifact discovery, missing-artifact fallback, and cache refresh.
- Determinism, immutable inputs, and absence of file/process I/O in pure graders.
- Ordered operational-value metrics, primary value, diagnostics, implementation digest, experiment lookup, events/artifacts, replay, and external adapter compatibility.
- Shared lookups, tool correlation, duplicate accounting, and phase isolation.
- Conclusion-only execution after unified-session collection and redaction.
- Matching persisted results and unified-session grader events.
- The same behavior in workflow execution and CLI replay.
- A measurable large-session performance bound for the default set.
- Grader-backed experiment reference validation.
- Read-only primary-grade reporting without Git, GitHub CLI, or Node execution.
- Retained-run scoping, observed zero, unavailable/error states, and explicit
  rejection of duplicate or conflicting recorded grade data.

## 9. Cross-session detectors

A grader measures one session; a detector evaluates a stream of comparable
measurements across sessions. A detector MUST be independent of UAS, GitHub,
storage, and wall-clock time. The caller owns selection, cohort assignment,
ordering, identity, deduplication, and persistence. Detectors MUST have bounded
statistical state, deterministic replay given identical configuration and
observation order, and explicitly versioned snapshots. Evaluation and
snapshotting MUST NOT advance state. Failed observation, restore, or optional
merge MUST NOT change state. The native Go interface is `Observe`, `Evaluate`,
`Snapshot`, and `Restore`, with `Merge` as a separate optional capability. No
detector configuration contains executable code.

### Threshold v1

The input is `{cohort, value}` with cohort `baseline` or `current` and value a
finite binary64 number or `null`. The latter increments `missing` only; zero is
a measurement. Nonfinite inputs, unknown cohorts, and out-of-bounds values
MUST be rejected. Absolute mode accepts only `current`. The state per cohort
is `{count, missing, mean}`. Empty state has internal `mean: 0`; the report
exposes its mean as `null`. Both counts are exact nonnegative integers, and
their sum per cohort MUST NOT exceed `2^53 − 1`. No observations are retained.

Configuration fields are `mode`, `direction` (`above` or `below`), a finite
`threshold`, and integer `min_samples` in `[1, 2^53 − 1]`. The sample minimum
applies to every required cohort independently and counts only measured values.
The directed difference `D` is current mean minus baseline mean for `above`,
and baseline minus current for `below`. A positive `D` is divergence in the
configured direction; the caller chooses whether that means regression or
improvement. Equality never detects.

| Mode | Score and detection rule | Constraints |
| --- | --- | --- |
| `absolute` | Score is the current mean. Detect strictly above or below a fixed limit in the grader's unit. | No baseline, bounds, or alpha. |
| `relative` | Score is `D / abs(baseline mean)`. Detect when score is strictly greater than `threshold` (a fraction, not percentage points). | Nonnegative threshold. Zero baseline yields insufficient data; no epsilon or implicit floor. Meaningful only on a scale with a meaningful zero and stable denominator. |
| `confidence` | Score is `D`. Detect when the lower confidence bound on the directed mean difference is strictly greater than `threshold` in the original unit. | Nonnegative threshold, finite positive-width `bounds: {lower, upper}` known in advance, and `0 < alpha < 1`. |

For confidence mode, let `W = upper − lower` and
`r(n) = W × min(1, sqrt(log(4 n (n+1) / alpha) / (2n)))`.
The reported `lower_bound` is `max(−W, D − r(n_baseline) − r(n_current))`.
Here `log` is natural. Use equivalent log-space arithmetic to avoid
overflow or underflow. Each cohort allocates `alpha / (2n(n+1))` to
sample size `n`, using a two-sided [Hoeffding bound](https://doi.org/10.1080/01621459.1963.10500830).
Summing across the two cohorts and all `n ≥ 1` gives at most `alpha` by the
union bound; subtracting the radii propagates uncertainty in both cohort
means. This intentionally conservative confidence sequence does not require
normality or equal variances. It requires bounded observations with a
constant conditional mean in each cohort given past observations (independent
samples from fixed populations suffice). Missingness and cohort assignment
must preserve that property. Correlated tasks, changing populations, selective
recording, and retrospective tuning can invalidate the interpretation. The
guarantee is for one predeclared stream and analysis, not a family of metrics,
segments, or cutoffs selected after inspection.

Evaluation outputs `{status, evidence}`. Evidence contains `current` and
`baseline` summaries, `score` (nullable), optional `lower_bound` (confidence
only), and optional `reason`. Status is `insufficient_data` for
`minimum_samples`, `zero_baseline`, or `unrepresentable_score`, in that order.
Otherwise it is `detected` or `not_detected`; the latter is not an equivalence
claim. No mode imputes data, resets state on a finding, or treats a session
grader's pass/fail flag as detector evidence.

### Snapshot and merge

The snapshot is a JSON object `{version: 1, kind: "threshold", config,
baseline, current}` with cohort state as defined above. Inapplicable `bounds`
and `alpha` are omitted. Restore and merge require matching kind, version,
configuration, and valid state. Snapshots are data only; unknown fields,
incompatible versions, missing or null cohort fields, nonfinite means, out-of-range counts, and payloads
larger than 4,096 bytes MUST be rejected. Callers MUST NOT use snapshots as
evidence of provenance or authenticity.

For a nonempty cohort the mean update has the form `a + (x − a)/n` after
incrementing `n`. Use the equivalent convex combination for opposite signs
to avoid overflow. A merge combines disjoint cohorts independently, adds
their counts, and computes their weighted mean using `nB/(nA+nB)` for shard
B; an empty measured shard has no mean contribution. Any overlap MUST be
prevented by the caller. This is a mean-only specialization of
[Welford's online updates](https://doi.org/10.1080/00401706.1962.10490022)
and [Pébay's pairwise formulas](https://www.osti.gov/biblio/1028931);
the separate accumulator/merge contract follows [Apache Beam's CombineFn](https://beam.apache.org/documentation/programming-guide/#combine).
Floating-point reductions need not be bitwise identical across merge trees or
implementations; fix the order and merge tree for replay. Near a numerical
decision boundary, different reduction orders can differ by rounding.

[Portable threshold fixtures](https://github.com/github/gh-aw/blob/main/specs/graders/threshold-detector-v1.json)
define observations in order (`repeat` defaults to one), expected evaluations,
and a transferable snapshot. Conformance requires matching statuses, counts,
nulls, and reasons, with numeric tolerance of `1e-12` for these vectors.
Implementations MUST also test sequential versus batch reduction, restoration
followed by continued observation, bounded growth, and merging disjoint shards.
Future detectors may use [River's incremental drift interface](https://riverml.xyz/dev/api/drift/ADWIN/)
and [Bifet and Gavaldà's ADWIN](https://doi.org/10.1137/1.9781611972771.42)
for adaptive mean change, [Page's CUSUM](https://doi.org/10.1093/biomet/41.1-2.100)
for calibrated small persistent shifts, and
[Howard, Ramdas, McAuliffe, and Sekhon](https://doi.org/10.1214/20-AOS1991)
for tighter time-uniform confidence sequences. Threshold v1 does not implement
those methods, detect distribution-only changes, find change points, or
perform online clustering. Ordered algorithms need an explicit state contract
and need not support merge.

### Historical replay

`gh aw logs WORKFLOW --detector CONFIG.json` discovers completed runs for one
workflow using `--count` (or `--last`), date, and branch filters. `gh aw audit
RUN_ID... --detector CONFIG.json` uses the supplied run IDs or URLs for one
workflow and repository (`--stdin` is also supported by audit). Both commands
emit a dedicated JSON report with version, configuration, implementation
identity, unit, exclusion counts, and evaluation. They do not run graders,
modify workflow runs, or invoke the normal logs or audit analysis pipeline.
They fetch only unexpired top-level `usage` and `graders` artifacts, inspecting
at most one latest attempt per selected run. When artifact names are prefixed for
`workflow_call`, replay resolves the prefix from the run's activation job and
does not pool artifacts from child invocations. Downloads and selected-file
extraction are bounded to 64 MiB per run.

```json
{
  "grader": "tool-success-rate",
  "baseline_before": "2026-07-01T00:00:00Z",
  "threshold": {
    "mode": "confidence",
    "direction": "below",
    "threshold": 0,
    "min_samples": 100,
    "bounds": {"lower": 0, "upper": 1},
    "alpha": 0.05
  }
}
```

The example tests for any decrease; its sample floor and error budget are
illustrative, not defaults. Set `baseline_before` (RFC 3339) for relative
and confidence modes; the latest attempt's start time strictly before the
cutoff selects `baseline`, and equality selects `current`. Omit it for
absolute mode. Both commands replay in attempt start-time, run ID, and attempt
order. The logs count caps selected runs, not valid observations; use a range
wide enough to include both cohorts.

Use full recorded schema-v2 `grader_results.json`, preferring the combined
downstream artifact over the conclusion artifact for the matching run ID and
attempt. Fall back to the `grader.result` event with grader/conclusion
provenance in the conclusion UAS JSONL when a matching results file is absent.
Only numeric `pass` and `fail` values count; `observed` is evidence-mode
dependent and MUST NOT be mixed into whole-session cohorts. Missing, null,
invalid values, incomplete runs, skipped/cancelled runs, and attempts that
cannot be verified are excluded and counted. Attempts lacking timestamps in
baseline modes cannot be assigned a cohort and do not count toward either
cohort's missing total. Transport and malformed-artifact errors fail the
report rather than silently passing. Custom grader and operational-value
implementation records must include their script digest. Mixed implementation
identities (including source digest), units, or operational-value primary metric
IDs MUST fail. The caller must still control for configuration and semantic
changes not encoded in that identity. CAO can consume the same observation
and snapshot contracts independently; this does not change CAO integration.

### Grader detection profiles

These profiles apply to whole-session results. A row groups IDs only when
they share the stated policy; the metric interpretations are per ID.
Always segment by workflow/task mix, grader implementation and configuration,
and evidence coverage. Fix the historical window before inspecting current
values. Use a sustained, owner-defined meaningful effect, or a hard policy
limit with real units, not a universal cutoff derived from the grader name.
A mean of per-session ratios weights sessions equally, not tool calls or
events. Sparse denominators, repeated tasks, and missing grades can dominate
apparent movement; compare denominator/coverage distributions separately.

The following policies apply wherever referenced in the table:

| Policy | Baseline, algorithms, thresholds, and sampling |
| --- | --- |
| **Bounded proportion** | Compare matched cohorts by native confidence threshold on the documented `[0,1]` scale (or by an externally specified absolute limit). Set a minimum per cohort by the predeclared effect and confidence width at the planned sample sizes; a conventional small sample floor is not sufficient. Diagnose coverage or denominator movement before attributing divergence. |
| **Quantity** | Compare stable cohorts with absolute budget/SLO or relative effect on a nonzero baseline; these are descriptive. For confidence, an externally justified finite range or separately specified bounded transformation is required; never use maxima learned from the same observations as bounds. Set a per-cohort floor using historical dispersion and a power/precision target. Heavy tails, exposure, and zero inflation may favor future quantile, count, or change-point models over a mean. |
| **Trajectory** | Use matched and reproducibly projected populations; do not apply a universal better/worse threshold. For meaningful directional questions apply Bounded proportion or Quantity according to the actual range; otherwise use future drift or calibrated change-point analysis. Plan cohort sizes by the expected movement and precision under a stable projection, including trace length, censoring, and algorithm work limits. |
| **Receipt** | Treat as instrumentation health, not behavioral quality. If the producer versions, coverage definitions, and eligible exposure are fixed, use Bounded proportion for coverage or Quantity for counts. Gate on comparable nonempty populations and the corresponding minimum; receipt gaps may be nonrandom. No default detector for task success. |
| **Unsuitable** | No standalone cross-session baseline, direction, threshold, or sample minimum can give the claimed behavioral interpretation from the recorded scalar. Use only as a local diagnostic or supply a separate comparable measurement contract. |

| Grader IDs and statistical interpretation | Policy and recommended segmentation | Interpretation of divergence and limitations |
| --- | --- | --- |
| `tool-success-rate`: fraction of calls successful; `tool-failure-count`: failed calls | Bounded proportion; Quantity. Segment by engine, tool mix and call volume. | Lower success or more failures suggests reliability loss; unfinished calls count as failures, not proof of wrong answers. |
| `retries`: recorded gateway retry count; `loops`: consecutive identical calls | Quantity. Segment by gateway, engine, task length, and relevant tool exposure. | Increases flag repeated work; planned polling/retries can be legitimate. |
| `trajectory-efficiency`: unique tool names per call | Trajectory / Bounded proportion. Segment by tool inventory and task type/length. | Lower means less tool diversity, not lower efficiency; higher can reflect unnecessary exploration. |
| `execution-step-count`: LLM requests; `execution-duration`: elapsed milliseconds | Quantity. Segment by engine/model, task size, and for durations runner and load. | Higher may indicate cost/latency regression; lower may reflect early termination. |
| `artifact-production`: number of outputs | Quantity only with a fixed expected output contract and output type. | Lower can flag missing outputs or less work; higher is not more value and can mean duplicates. |
| `policy-near-miss`: per-session fraction of keyword-identified guard objectives unsatisfied when a safe-output event was observed; `skill-constraint-coverage`: configured constraints exercised and passed | Bounded proportion. Segment by policy or skill rules, outcome selection, and applicability. | More misses or less coverage signals a guard-execution change; heuristic guard identification and recorded safe outputs do not establish policy compliance. |
| `exploration-error`: unmet objectives linked to insufficient search; `exploitation-error`: unmet objectives linked to unused evidence | Bounded proportion. Segment by objective definitions, task family, and evidence policy. | Higher means more recorded attribution of that failure mode; not independently verified causation. |
| `state-revisit-probability-rep`: fraction of revisited states; `recurrence-rate`: density of recurrent pairs; `recurrence-determinism`: recurrent points in diagonal repeats; `recurrence-laminarity`: recurrent points in vertical runs; `recurrence-trapping-time`: mean vertical line length | Trajectory; trapping time uses Quantity. Segment by state projection, sequence length, recurrence configuration, and task. | Higher can indicate repetition or stagnation; structured routines legitimately recur, and undefined/work-limited traces are missing. |
| `event-entropy-rate`: normalized conditional event entropy; `lempel-ziv-trajectory-complexity`: normalized sequence novelty | Trajectory / Bounded proportion. Segment by event alphabet, length, projection, and task. | Higher means less predictable or more novel execution, not improvement; lower may be routine determinism or looping. |
| `tool-output-consumption-rate`: outputs referenced later; `end-to-end-lineage-completeness`: final outputs linked to evidence; `action-provenance-coverage`: consequential actions linked to evidence | Bounded proportion. Segment by recorder, evidence graph, action/output mix, and attainable denominators. | Lower flags degraded recorded use or traceability; links are not evidence correctness. |
| `premature-termination-gap`: unsatisfied completion conditions; `evidence-saturation-stopping-lag`: events after objectives were satisfied | Quantity. Segment by objective count, task complexity, allowed closeout, and evidence signals. | Higher suggests missing completion or slower closeout, respectively; the latter is conditional on observed saturation. |
| `dependency-order-violation-rate`: objectives completed before prerequisites; `objective-coverage`: declared objectives completed; `grounding-accuracy`: actions valid in recorded state | Bounded proportion. Segment by dependency graph, objective contracts, and state coverage. | Higher order violations or lower coverage/grounding flags recorded execution degradation; incomplete reference evidence is not a zero. |
| `tool-wise-score`: parameter-weighted correct prefix; `trajectory-ndtw`: similarity to a reference trajectory; `process-alignment-fitness`: checks allowed by a process model | Bounded proportion. Segment by pinned reference trajectory or process model and task family. | Lower indicates divergence from that reference, not necessarily poorer performance; valid alternative paths can score lower. |
| `code-search-recall`: reference patch files found; `code-read-precision`: read/inspected files in reference patch; `code-edit-precision`: edited files in reference patch | Bounded proportion only on benchmarks with stable reference policy. Segment by benchmark, patch size, and repository. | Lower indicates less reference overlap. Legitimate discovery and alternative fixes can score lower; unsuitable as generic production accuracy measures. |
| `working-set-rebuild-factor`: cumulative input over peak request; `context-growth`: total tokens over first request; `context-growth-rate`: net input change per task call | Quantity. Segment by model, tokenizer, task length, initial context, and compaction policy. | Increases suggest amplification or faster growth; a small first request or a changed request mix can drive ratios. Growth rate can be signed. |
| `peak-context-input-tokens`: maximum recorded proxy input; `peak-context-tokens`: maximum inference input plus output; `mean-context-tokens`: average inference input; `p95-context-tokens`: within-session input p95; `total-conversation-tokens`: sum of final segment lengths | Quantity. Segment by model/tokenizer, coverage scope, and task size. | Higher indicates more context exposure under the specified statistic. Mean of session peaks or p95s is not the corresponding request-level statistic. |
| `context-depth-work`: context length weighted by generated tokens and summed; `output-weighted-context-depth`: depth work per generated token; `context-window-utilization`: maximum occupancy relative to capacity | Quantity; use Bounded proportion for utilization only if valid observations are known to be in `[0,1]`, otherwise use a capacity budget. Segment by model/tokenizer, window and output mix. | Increases suggest deeper generation or capacity pressure, not necessarily waste. |
| `compaction-count`: successful compactions; `compaction-latency`: total attempt time; `compaction-summary-tokens`: summary generation volume; `compaction-tokens-reclaimed`: summed positive context reductions | Quantity. Segment by policy, model, task size, attempts, and window. | Higher count/cost suggests more compaction activity; higher reclaimed volume signals compression, not retained utility. |
| `compaction-failure-rate`: failed attempts per attempt; `compaction-overhead-ratio`: share of inference tokens used for compaction; `post-compaction-repetition-rate`: eligible actions repeated after a boundary | Bounded proportion. Segment by compaction policy, model, task, action coverage and opportunity count. | Higher suggests failure, overhead, or rework; this does not identify why the compactor ran. |
| `compaction-retention-ratio`: summed post- over pre-compaction sizes; `actions-per-compaction`: task actions per successful compaction | Quantity. Segment by model, compaction policy, window and task. | Higher retention can mean less compression or necessary context; higher actions per compaction can mean less frequent compaction or a different action rate. |
| `history-retrieval-count`: attempts; `history-retrieval-tokens`: evidence volume; `history-retrieval-latency`: total measured retrieval time; `history-retrieval-depth`: mean source-local event distance | Quantity. Segment by provider, retrieval policy, workload, and attempt count. | Higher signals more frequent, larger, slower, or deeper retrieval respectively; none establishes relevance. |
| `history-retrieval-hit-rate`: successful nonempty matches; `history-retrieval-failure-rate`: failed attempts; `history-retrieval-overhead`: attributed tokens per inference tokens; `history-retrieval-redundancy-rate`: returned IDs already seen; `history-retrieval-truncation-rate`: explicitly truncated attempts | Bounded proportion when attribution establishes a `[0,1]` range; otherwise Quantity. Segment by provider, corpus, retrieval policy, budget, and attempts. | Lower hits or higher failures, overhead, redundancy, or truncation flags a retrieval change. Hits do not establish quality and repeated evidence can be intentional. |
| `post-compaction-recall-rate`: successful compactions followed by retrieval within the action window | Unsuitable as a standalone recall or regression signal. Keep action-window and retrieval policy fixed even for diagnostic use. | Higher can mean better recovery, more forgotten context, or a changed retrieval policy. Use paired task evidence to disambiguate; no directional default. |
| `token-accounting-coverage`: complete request-token receipts; `tool-result-coverage`: matching tool completions; `subagent-trace-coverage`: matching subagent completions; `repo-memory-saved-version-coverage`: saved records with branch and commit | Receipt / Bounded proportion. Segment by recorder, runtime, schema, and eligible feature. | Lower flags weaker observability or attribution; missing terminals may also reflect real interruptions. |
| `subagent-fanout`: direct child launches; `recursion-depth`: deepest recorded spawn; `subagent-token-ratio`: attributed subagent token share | Quantity for counts/depth; Bounded proportion for share. Segment by orchestration policy, model and task. | Higher indicates more delegation/depth/share, not regression without a budget or fanout policy. Missing descendants can bias estimates. |
| `model-routing-call-count`: requests attributed to routing classifier; `model-routing-input-token-ratio`: its share of recorded inputs | Quantity; Bounded proportion for share. Segment by routing policy, provider and token coverage. | Higher flags routing overhead or activation changes; not model selection quality. |
| `retry-duration-overhead`: time spent in retries excluding backoff; `retry-recovery-rate`: successful recovery among closed failed-first chains; `repeated-failure-signature-count`: repeated failure signatures | Quantity for time and count; Bounded proportion for recovery. Segment by harness version, retry policy, task, and failure exposure. | Higher overhead/repeats or lower recovery flags retry deterioration; open and failed-first populations can change with censoring. |
| `unconfirmed-publication-head-rate`: successful publication verdicts with unconfirmed heads | Receipt / Bounded proportion. Segment by publication producer, verification policy, and output type. | Higher means more explicitly unconfirmed revisions, not proof of incorrect publication. |
| `network-denial-count`: recorded agent firewall denials | Quantity. Segment by policy, firewall version, network exposure, and task. | Higher indicates more denied operations; neither high nor low establishes compromise, and policy changes move the count. |
| Custom IDs and reserved `operational-value`: author-defined scalar and ordered primary metric, respectively | Unsuitable by default. With a documented unit, stable script digest/configuration, direction, population, and primary metric identity, select a policy above and predeclare its minimum. | A source digest is not a measurement contract. Do not infer longitudinal attributed value from this grade or pool unlike workflow metrics. |

### Default tool and token evidence

The tool graders count recorded attempts, not just failures the agent never
recovers from. A completed call with a structured nonzero numeric `exitCode`
counts as failed even if it reports success, and a later successful call does
not erase that failure. Output text is not used to infer exit codes.

When no tool calls are recorded, `tool-success-rate` and
`trajectory-efficiency` return `unavailable` with `no tool calls recorded`:
neither ratio has a denominator. The `tool-failure-count` and `loops` counts
remain zero.

`working-set-rebuild-factor` divides cumulative cache-inclusive input by peak
cache-inclusive request input. `context-growth` divides the sum of those inputs
and their outputs by the first request's input and output on the same basis.
Both use agent-phase `firewall.token_usage` records when present, otherwise
agent-phase `usage.report` records. An explicit `usage.inputTokensIncludeCache`
of `true` uses input as recorded; `false` adds the cache-read and cache-write
counts. Without a flag, legacy provider accounting applies: Anthropic reports
uncached input, while OpenAI, Azure OpenAI, GitHub Copilot, and unspecified
providers are treated as already including cache reads (not writes).
If any selected request lacks valid input or a required cache count, or if the
denominator is zero, the result is `unavailable`.

These semantics use `gh-aw/graders` implementation version 4. Version 4 counts
structured nonzero tool exit codes as failures; version 3 did not. Do not compare
changed measurements across implementation versions as if the formulas were
unchanged. Recorded results MUST retain their original identity and values;
regrading produces separate results. The result schema remains version 2.

## 10. Change log

### Version 0.11.0

- Advance the built-in implementation identity to version 4 for nonzero tool
  exit failure semantics, without rewriting prior results or changing the schema.

### Version 0.10.0 — 2026-12-10

- Require native replay to preserve built-in results, diagnostics, and implementation
  identity, with JavaScript fallback for unsupported definitions.
- Require offline regrading to digest the selected runtime, including applicable
  native source, without rewriting recorded results.

### Version 0.9.0

- Specify native incremental detectors, threshold modes, portable state and fixtures,
  historical replay, and detection profiles for all registered graders.

### Version 0.8.0

- Defines read-only primary-grade reporting through the existing logs export.
- Separates session-only grading, report-side measurements, and later native
  lifecycle observations; CAO and campaigns are optional consumers.
- Clarifies that downstream custom results do not rewrite the conclusion session.
- Leaves grader artifact schema version 2 and session serialization unchanged;
  adds no execution runtime, sandbox, datastore, or external lake integration.

### Version 0.7.0

- Removes `graders.operational-value.run` Bash and its compile, runtime, replay,
  resource, and lint surfaces.
- Requires explicit migration to restricted `graders.operational-value.script`.
- Preserves ordered metrics, primary mapping, artifacts, events, experiments,
  replay, and implementation digests through JavaScript.

### Version 0.6.0

- Adds reserved `graders.operational-value.script` through the restricted
  JavaScript custom-grader lane.
- Preserves ordered metrics, primary value, source identity, digest, artifacts,
  events, experiments consumption, and CLI replay/regrading.
- Introduced restricted operational-value JavaScript before Bash removal.

### Version 0.5.0

- Restores repository-owned `operational-value.run` Bash only in the separate job.
- Replaces legacy evaluator request input with the published unified-session file.
- Adds shared Bash AST file-write checking during compilation and lint.

### Version 0.4.0

- Restores pure custom JavaScript in an isolated downstream job.
- Keeps all user-provided JavaScript out of conclusion.
- Adds conditional audit downloads of combined custom-results artifacts.

### Version 0.3.0

- Replaces file-based trace inputs with the in-memory unified session.
- Moves grading to conclusion and enables fast built-ins by default.
- Removes custom inline and operational-value executable graders.
- Retains opt-in bounded trajectory analyses and shared pure lookup helpers.
