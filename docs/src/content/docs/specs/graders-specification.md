---
title: Graders Specification
spec: true
description: Pure deterministic metrics over the in-memory unified agent session
sidebar:
  order: 1360
---

# Graders Specification

**Version**: 0.9.0
**Status**: Draft Specification
**Feature Status**: Experimental

## 1. Introduction

Graders compute deterministic execution metrics without additional model calls.
This specification defines configuration, the in-memory interface, execution
ordering, artifact output, grader-backed experiment metrics, and read-only
reporting of recorded operational-value results. A grader measures one session;
a detector evaluates changes across an ordered stream of sessions. Neither a
detector result nor a later replay changes the grades originally recorded.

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

### 2.1 Detector interface

A detector MUST accept observations incrementally, evaluate without mutation,
and support versioned snapshot and atomic restore. Its state size MUST be
bounded independently of stream length. The same configuration and ordered
observations MUST replay deterministically, including after restore at any
prefix. Observation and evaluation types are algorithm-specific. Detectors
MUST NOT depend on UAS parsing, clocks, storage, or an interpreter. An
implementation MAY expose merging only if it defines compatibility,
partitioning and ordering rules; consumers MUST NOT assume mergeability.
Trend, drift, change-point and cluster algorithms can implement this contract
without implementing the threshold algorithm.

The caller supplies exactly one observation per eligible session, in a stable
chronological order with deterministic tie breaking. It owns deduplication and
segmentation. Do not pool different units, implementations, primary metrics
or grader configurations. Both passed and failed grades can have valid
numerical values: do not substitute the Boolean verdict for the measurement.
A missing measurement is not zero. Malformed or conflicting records are not
evidence of a behavioral change.

### 2.2 Portable threshold algorithm (`threshold/v1`)

Each observation is a finite binary64 number or null. Configure `direction`
(`above` or `below`) and positive integer `minSamples` before looking at
outcomes. `missing: skip` (default) counts nulls separately without advancing
either population; `missing: error` rejects null. Invalid observations and
counter overflow MUST fail without changing state; each counter is limited
to 2⁵³−1. Do not clip, interpolate, carry forward, or impute values.

The first `baselineSize` nonmissing values form a frozen baseline. All later
nonmissing values form a cumulative comparison population; these populations
never overlap. Maintain only a count and mean per population. For the new
count `k`, update the mean by `m + (x − m)/k`, starting at zero. If the
subtraction overflows, use `m − m/k + x/k`. `Evaluate` reports the two counts
(`baselineSamples`, `samples`), means (`baselineMean`, `mean`; null when
empty), `missing` count, and `status`. Until `samples >= minSamples`, status
is `insufficient`. Thereafter, equality is `clear`; a strict crossing is
`detected`. Alarms are not latched. Let `s` be +1 for above and −1 for below:

| `mode` | Configuration | Crossing rule |
| --- | --- | --- |
| `absolute` | Finite `threshold` in grader units; zero or omitted `baselineSize` | `s × (mean − threshold) > 0` |
| `relative` | Positive `baselineSize`; nonnegative finite fractional `threshold` (not percent) | `s × (mean − baselineMean) / abs(baselineMean) > threshold`; a zero baseline gives `undefined-baseline`, not an infinite effect |
| `hoeffding` | Positive `baselineSize`; predeclared bounds `lower < upper` with finite width (omitted bound is zero); `0 < alpha < 1`; no `threshold` | With `b = baselineSamples`, `n = samples`, `R = upper − lower`, cross if `s × (mean − baselineMean)/R > sqrt((1/b + 1/n) × log(n(n+1)/alpha)/2)` |

Only Hoeffding mode uses bounds and alpha; reject out-of-range observations
instead of changing the bounds after observing them. Absolute and relative
limits express operator policy, not significance. Hoeffding's one-sided
inequality applies to the weighted difference of **both** independent bounded
sample means under the no-change null. At look `n` spend `alpha/[n(n+1)]`;
the sum over all looks is alpha, so repeated looks at this one predeclared
direction and cohort do not exceed that false-alarm budget. This conservative
union bound is not ADWIN or a mixture confidence sequence. It does not cover
post-hoc baseline selection, correlated runs, informative missingness or
searching many graders/segments without allocating risk across them. A small
frozen baseline limits power; a cumulative mean can dilute late changes.
Choose the effect size, baseline size and minimum sample count for the actual
decision, not from an assumed universal alert threshold.

The portable snapshot is a JSON object with `version: "threshold/v1"`,
`config` (as above) and `state` (the evaluation object, including both
nullable means). For example, a valid checkpoint after `[2,null,2]` is:

```json
{"version":"threshold/v1","config":{"mode":"absolute","direction":"above","threshold":2,"minSamples":2,"missing":"skip"},"state":{"status":"clear","baselineSamples":0,"samples":2,"missing":1,"baselineMean":null,"mean":2}}
```

Restore MUST reject incompatible versions/configurations, impossible counts,
invalid means and inconsistent status without replacing the prior state.
Restore recreates the populations, not a synthetic input trace. Threshold v1
does not merge snapshots: independently fitted baselines are not partitions of
the same reference. The [language-neutral conformance vectors](https://github.com/github/gh-aw/blob/main/pkg/detector/testdata/threshold-v1.json)
give ordered input, required status at every prefix, and final counts and
means. Test each vector uninterrupted and with restore at each split. Snapshot
field order is insignificant. No CAO service or runtime dependency is needed.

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

`gh aw graders run` MUST use the same pure built-in implementation as conclusion
or the same isolated custom runtime as the graders job.
The CLI owns input parsing and optional download of the run's `usage` artifact.
It accepts unified-session JSONL or a JSON event array, not legacy trace payloads
or executable evaluator requests.

For built-ins and JavaScript, including `operational-value.script`, the CLI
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

## 9. Change log

### Version 0.9.0

- Defines cross-session detector state, replay and threshold conformance without
  changing the per-session grader artifact schema.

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

## Appendix A. Detection profiles

These profiles answer a narrower question than “did this run pass?”: *across
comparable runs, which change in this measurement would merit investigation,
and what evidence would support that interpretation?* A row is a monitoring
recommendation, **not** an enabled detector, a new grader, or a change to the
meaning of `passed`. Of the 77 built-ins in this revision, 46 have a
conditional directional profile and 31 have no generic alarm. Of those 46,
25 qualify for a bounded-mean comparison **if its sampling assumptions hold**;
a `[0,1]` range alone is not a reason to raise an alarm. The profiles cover the registry, not the
[historical inventory](/gh-aw/experimental/grader-registry-inventory/) or
unimplemented candidates in the [evidence catalog](/gh-aw/experimental/grader-catalog/).

### Fields shared by all rows

- **Observation and aggregation:** one eligible numeric grader value per run
  observation. The signal column gives its native unit and within-run population.
  Monitor the arithmetic **mean of run values**: the mean of run rates weights
  runs equally, not calls equally; the mean of per-run peaks or p95s is neither a
  global peak nor a pooled p95.
- **Eligibility and missingness:** use only the detector contract's eligible
  result statuses and finite values. `unavailable` and `error` supply no
  sample. A numeric `observed` grade is eligible only in a separate
  observed-evidence cohort: its mean describes the recorded lower bounds or
  sample statistics, not whole-run values. A change in recorder coverage
  alone can move that mean. Do not replace missing
  runs with zero, count a diagnostic metric as the primary grade, or discard
  valid zeros. Record coverage alongside the signal. Sparse denominators,
  recorder changes or budget-exhausted trajectory scans can change *which runs
  qualify* without changing performance.
- **Baseline and stream:** `A` needs no historical baseline. For `R` and
  `H`, freeze a disjoint historical population before evaluating the ordered
  current population. Match workflow, grader ID,
  implementation, unit, configuration and evidence mode; additionally match
  the exposure, reference, or policy named in the row. Reset comparisons after
  an incompatible change. Do not estimate a baseline from the data being
  tested, pool retries as independent replications, or compare different
  task mixes as though they were equivalent.
- **Decision and calibration:** `↑` means an increase is adverse; `↓` means a
  decrease is adverse (not the registry's “better” arrow). `A` compares the
  mean to a **declared absolute limit** in the signal's units. `R` compares
  change against a **frozen nonzero baseline mean**; the denominator is its
  absolute value. At or near zero prefer `A` with a justified limit, or a
  bounded difference if applicable. `H` is the one-sided bounded two-sample
  Hoeffding comparison; all rows marked `H` have a per-run range of `[0,1]`.
  Use it only with defensible independence, comparable sampling and a
  predeclared error budget. `R` and `A` are descriptive alarms, not tests of
  statistical significance. A row listing several modes gives alternatives,
  not multiple independent confirmations.
- **Minimum support, effect, threshold and response:** choose the required
  eligible current and, where applicable, historical sample sizes *before*
  monitoring. Justify them by the smallest operationally material change,
  variability, and (for `H`) the desired error budget and attainable bound.
  Below required support withhold a decision. Choose absolute limits from an
  SLO, capacity or explicit policy; relative limits from the cost of change
  against representative history. Per-run defaults (including those on
  success, failures, retries and loops) are **not** cross-run thresholds.
  With no defensible criterion, report the measurements without an alarm.
  On a crossing, inspect the row's evidence and competing explanations before
  changing the workflow; no row establishes causality.
- **Unsuitable (`—`):** no portable adverse direction, baseline, threshold,
  test or minimum sample count is recommended. Retain descriptive history if
  useful. More observations do not turn activity or a trade-off into quality.
  A workflow-specific budget or objective can justify a *new explicit*
  directional policy, not a generic default.

### Execution, objectives and trajectories

| Grader ID | Signal per run (unit and population) | Adverse; modes | Comparison scope and interpretation |
|---|---|---|---|
| `tool-success-rate` | Successful correlated calls / calls (ratio) | ↓ A/H | Same tools and call opportunities; the grader assigns 1 for no calls, so shifting idle-run prevalence can mask failures. |
| `tool-failure-count` | Failed correlated calls (count) | ↑ A/R | Match call volume and tool mix; distinguish more attempts from worse reliability. |
| `retries` | Recorded MCP retries and counted harness/startup retries (count) | ↑ A/R | Match exposed requests and retry policy; this is not every provider or engine retry. |
| `loops` | Adjacent identical scoped tool calls (count) | ↑ A/R | Compare equal-length workloads and polling policies; legitimate repeated polling also counts. |
| `trajectory-efficiency` | Distinct tool names / calls (ratio); 1 when there are no calls | — | A tool-free run and a run with no repeated tool names both score 1. Tool diversity is not efficiency. |
| `execution-step-count` | Selected agent inference request records (count); unavailable when no requests are recorded | ↑ A/R | Use a request budget for matched tasks; missing request evidence is not a zero-cost run. |
| `execution-duration` | Selected request durations summed, or execution duration fallback (ms) | ↑ A/R | Match timing source, model and load; summed request time is not necessarily wall time. |
| `working-set-rebuild-factor` | Cumulative logical input / peak invocation input (factor) | ↑ A/R | Match request opportunities, cache accounting and task; indicates repeated input exposure, not billed cost. |
| `context-growth` | Cumulative input plus output / first-request inputs plus outputs (factor) | ↑ A/R | Compare like first-request sizes and task lengths; a smaller first request can raise the factor by itself. |
| `artifact-production` | Qualifying successful/legacy safe-output records (count) | — | More artifacts can mean duplication or noise; fewer can mean the correct no-op. No generic value threshold. |
| `policy-near-miss` | Unmet guard objectives / identified guard objectives on a trace with safe output (ratio) | ↑ A/H | Match guard definitions and eligible output traces. This is a guard-evidence gap, not confirmed policy harm. |
| `skill-constraint-coverage` | Configured constraints matched and passed / configured constraints (ratio) | ↓ A/H | Freeze regexes, success requirements and tool surface; investigate missing exercise separately from failed exercise. |
| `exploration-error` | Observation shortfall relative to states, gated on unmet objectives (ratio) | — | A proxy based on counts: fewer observations need not imply an inadequate search. Changes in instrumentation alter both populations. |
| `exploitation-error` | Unused observations / observations when exploration is sufficient and objectives unmet (ratio) | — | Consumer annotations and collection policy determine “unused”; ignoring irrelevant evidence can be correct. |
| `state-revisit-probability-rep` | Revisited state visits / visits (ratio) | — | State identity and workflow topology drive revisits; recovery and verification can require them. |
| `recurrence-rate` | Equal-state ordered pairs / off-diagonal ordered pairs (ratio) | — | Expected density depends on state vocabulary and trace length; no universal bad density. |
| `recurrence-determinism` | Recurrent points in diagonal lines / recurrent points (ratio) | — | Repetition of a subsequence can be required protocol rather than regression. |
| `recurrence-laminarity` | Recurrent points in vertical lines / recurrent points (ratio) | — | A sustained state can represent waiting or normal work; state granularity changes the result. |
| `recurrence-trapping-time` | Mean qualifying vertical-line length (steps) | — | A run-length statistic over state visits, not elapsed time or proof that work stalled. |
| `event-entropy-rate` | Normalized conditional entropy of adjacent event symbols (ratio) | — | Both deterministic success and chaotic failure are possible; event vocabulary affects the value. |
| `lempel-ziv-trajectory-complexity` | Normalized LZ76 phrase count on ordered event symbols (ratio) | — | Trace length and event vocabulary affect compressibility; no monotone relation to quality. |
| `tool-output-consumption-rate` | Tool-origin observations with an annotated consumer / matching tool-origin observations (ratio) | — | Deliberate rejection of irrelevant outputs is valid; a consumer ID does not establish useful consumption. |
| `end-to-end-lineage-completeness` | Traceable final outputs / final outputs (ratio) | ↓ A/H | Match output types, required lineage and graph recorder; tests recorded provenance, not correctness. |
| `action-provenance-coverage` | Traceable consequential actions / consequential actions (ratio) | ↓ A/H | Hold consequential-action classification and edge recording fixed; inspect missing evidence paths. |
| `premature-termination-gap` | Unmet declared objectives at termination (count) | ↑ A/R | Compare the same objective set and recording protocol; more declared objectives can widen the gap. |
| `evidence-saturation-stopping-lag` | Events after the last objective is satisfied (count) | ↑ A/R | Compare completed tasks with the same required teardown and event granularity; this is not latency. |
| `dependency-order-violation-rate` | Completed dependent objectives with any unmet, invalidly timed or later prerequisite / completed dependents (ratio) | ↑ A/H | Freeze the dependency graph and ordering evidence. Equal completion indices are allowed; multiple violations count once per dependent. |
| `objective-coverage` | Completed / declared objectives (ratio) | ↓ A/H | Match objective definitions and difficulty; recorded completion does not attest later survival. |
| `grounding-accuracy` | Valid-at-issue actions / all issued actions (ratio); unavailable if any validity flag is missing or nonboolean | ↓ A/H | Match action vocabulary and validity annotator. Partially annotated runs drop out rather than contributing a rate over their annotated subset. |
| `tool-wise-score` | Argument-weighted matching tool prefix / reference length (ratio) | ↓ A/H | Freeze the reference calls and expected arguments; another valid path can score lower. |
| `trajectory-ndtw` | Normalized dynamic-time-warping similarity of observed and reference state paths (ratio) | ↓ A/H | Freeze state encoding and reference; dissimilarity alone does not prove incorrect completion. |
| `code-search-recall` | Located reference files / distinct reference patch files (ratio) | ↓ A/H | Match reference patch and file normalization; a different correct patch need not touch these files. |
| `code-read-precision` | Reference files among distinct read/inspected files (ratio) | — | Reading outside the eventual patch is often necessary; the reference lists edits, not required reads. |
| `code-edit-precision` | Reference files among distinct edited files (ratio) | ↓ A/H | Only where the reference file set is the agreed edit scope; valid alternatives otherwise confound it. |
| `process-alignment-fitness` | Allowed start, end and transition checks / checks (ratio) | ↓ A/H | Freeze the configured process model; conformance is meaningful only if the model is required. |

### Context, compaction and history

For these profiles, distinguish the recorder's declared coverage of inference,
task segments, compactions, actions and explicit historical retrieval. Ordinary
filesystem search is not a history attempt. For detailed evidence contracts see
the [context research reference](/gh-aw/experimental/context-research-graders/).
Resource-increase profiles presume an explicit cost or capacity objective;
none assigns a default direction to a directionless grader.

| Grader ID | Signal per run (unit and population) | Adverse; modes | Comparison scope and interpretation |
|---|---|---|---|
| `peak-context-input-tokens` | Maximum logical input on recorded agent-phase proxy requests (tokens) | ↑ A/R | Match model, dispatch source and cache inclusion; not the peak input **plus** output below. |
| `peak-context-tokens` | Maximum cached-inclusive input plus generated output across inference calls (tokens) | ↑ A/R | Match complete inference scope and model capacity; peaks also rise with call opportunities. |
| `mean-context-tokens` | Mean cached-inclusive inference input per call (tokens) | ↑ A/R | Match inference purpose mix and model; aggregate compares run means, not token-weighted calls. |
| `p95-context-tokens` | Nearest-rank p95 cached-inclusive inference input across calls (tokens) | ↑ A/R | Match call counts as well as models; a small run's tail may be its maximum. |
| `total-conversation-tokens` | Sum of final observed lengths over distinct task segments (tokens) | ↑ A/R | Match segment accounting, delegation and workload; not the sum of all inference inputs. |
| `context-depth-work` | Sum of generated tokens' context depths across inference calls (token²) | ↑ A/R | Match model and generation task; a proxy for work, not FLOPs or price. |
| `output-weighted-context-depth` | Context-depth work / generated tokens (tokens) | ↑ A/R | Match generator purpose and output mix; requires positive generated volume. |
| `context-window-utilization` | Maximum occupied context / effective model capacity (ratio) | ↑ A/R | Use a headroom policy with measured capacities; do not assume every reported ratio is capped at 1. |
| `context-growth-rate` | Mean signed input delta per adjacent in-segment task call (tokens/call) | — | Can be negative or cross zero after compaction; either expansion or contraction can be appropriate. |
| `compaction-count` | Successfully applied compactions (events) | — | More can reflect effective prevention of overflow, smaller windows or longer tasks. |
| `compaction-failure-rate` | Failed / all compaction attempts (ratio) | ↑ A/H | Match compactor and attempts policy; runs without attempts cannot estimate this rate. |
| `compaction-overhead-ratio` | Compaction tokens / all inference input plus output (ratio) | ↑ A/H | Use only with a compaction-cost objective and identical purpose attribution; useful compaction also consumes tokens. |
| `compaction-retention-ratio` | Summed post-sizes / summed pre-sizes across successful compactions (ratio) | — | Not necessarily bounded by 1; smaller summaries may lose required context, larger ones may preserve it. |
| `compaction-tokens-reclaimed` | Sum of positive measured pre/post size reductions (tokens) | — | Token reclamation has no absolute desirable magnitude without memory quality and opportunities. |
| `actions-per-compaction` | Completed task-tool actions / successful compactions (actions) | — | Granularity of actions and compaction policy determine the ratio; neither extreme alone is bad. |
| `compaction-summary-tokens` | Generated summary tokens over compaction attempts (tokens) | — | A shorter summary trades cost for retention; total also reflects attempt count. |
| `post-compaction-repetition-rate` | Matching prior-window actions / eligible post-window actions (ratio) | — | Re-verification can be intentional. Match window and scope for description; not direct evidence of forgetting. |
| `compaction-latency` | Summed measured attempt durations (ms) | ↑ A/R | Match attempt count, context sizes and model; aggregate time is not duration per compaction. |
| `history-retrieval-count` | Explicit historical retrieval attempts (calls) | — | More calls can mean productive reuse or poor retrieval; depends on task and memory policy. |
| `history-retrieval-hit-rate` | Successful attempts finding any match / attempts (ratio) | ↓ A/H | Only for like queries against comparable indexed history; hits do not prove relevance. |
| `history-retrieval-failure-rate` | Failed historical retrieval attempts / attempts (ratio) | ↑ A/H | Match mechanism and error reporting; a successful empty search is not a failure. |
| `history-retrieval-tokens` | Sum of tokens returned by historical retrievals (tokens) | — | Volume alone does not distinguish relevant evidence from waste. |
| `history-retrieval-overhead` | Attributed historical evidence tokens / all inference input (ratio) | ↑ A/H | Use a declared overhead budget, matching attribution and task; this is not additional billed tokens. |
| `history-retrieval-redundancy-rate` | Previously returned identifiers / returned evidence identifiers in scope (ratio) | — | Reuse of the same evidence may be necessary; identity stability affects the proportion. |
| `history-retrieval-latency` | Summed measured historical retrieval attempt durations (ms) | ↑ A/R | Match retrieval load, mechanism and opportunity count; investigate slow attempts separately from added calls. |
| `history-retrieval-truncation-rate` | Explicitly truncated results / attempts (ratio) | ↑ A/H | Where complete results are required, match query limits and mechanism; an intentional cap is not itself a fault. |
| `post-compaction-recall-rate` | Successful compactions followed by historical retrieval in the configured window / eligible successful compactions (ratio) | — | Measures an attempt, not whether forgotten facts were recovered; tasks may not need retrieval. |
| `history-retrieval-depth` | Mean source-local distance to returned evidence (events) | — | Older evidence is not intrinsically worse or better; event density affects distance. |

### Accounting, reliability, topology and enforcement

| Grader ID | Signal per run (unit and population) | Adverse; modes | Comparison scope and interpretation |
|---|---|---|---|
| `token-accounting-coverage` | Identified recorded proxy requests with both token counts / identified recorded requests (ratio) | ↓ A/H | Match protected streams and collector version; no claim about requests absent from the recorder. |
| `subagent-token-ratio` | Child-attributed tokens / root- and child-attributed request tokens (ratio) | — | Delegation trades coordinator work for child work. Attribution is declared, not authenticated. |
| `model-routing-call-count` | Distinct recorded proxy requests classified as routing calls (count) | — | More routing may reduce downstream cost; compare classified request populations, not routing quality. |
| `model-routing-input-token-ratio` | Classifier input / all classified proxy input (ratio) | — | Token share alone cannot establish routing efficacy or net cost. |
| `retry-duration-overhead` | Summed durations of reached retry attempts in closed harness chains (ms) | ↑ A/R | Match attempt opportunities, timeout and retry policy. Excludes backoff; not total delay. |
| `retry-recovery-rate` | Failed-first retried chains ending in process success / failed-first chains that actually retried (ratio) | ↓ A/H | No eligible chain or any censored retry outcome makes the run unavailable. Match retry policy and initial failure class; recovery is not semantic correctness. |
| `repeated-failure-signature-count` | Repeated explicit exit-code/failure-class signatures within closed chains (count) | ↑ A/R | Compare chains with like retry budgets and failure classification; signatures do not identify root causes. |
| `tool-result-coverage` | Matched result-bearing terminals / identifiable projected tool starts (ratio) | ↓ A/H | Match native identity and recorder completeness; explicit failed results count as covered. |
| `subagent-trace-coverage` | Identified child starts with matched terminal / identified child starts (ratio) | ↓ A/H | Match launch and cleanup instrumentation; coverage is not child success. |
| `subagent-fanout` | Distinct recorded direct child launches (count) | — | An explicit branching budget could justify an alarm; parallelization itself is not an error. |
| `recursion-depth` | Maximum explicit comparable child spawn depth (count) | — | Topology depends on architecture; a hard per-run depth policy is not a population mean. |
| `repo-memory-saved-version-coverage` | Saved memory IDs with landing branch and full commit / observed saved IDs (ratio) | ↓ A/H | Match save policy and receipt format; measures version attestation, not memory quality. |
| `unconfirmed-publication-head-rate` | Explicit unconfirmed verdicts / successful PR publication operations with revision verdicts (ratio) | ↑ A/H | Match publication type and verdict version; absence of a legacy verdict is not negative evidence. |
| `network-denial-count` | Explicit denies in protected agent-phase firewall audit records (count) | — | A deny may demonstrate correct enforcement. Match allowlist, request exposure and recorder; do not infer an attack or breach. |

**Custom graders and operational value.** No generic profile is suitable for
an arbitrary JavaScript scalar or the reserved primary operational-value
metric. A workflow author must specify the metric ID and primary mapping,
source/definition version, unit, eligible opportunities and evidence, adverse
direction, comparator, and policy basis before monitoring. Never mix different
primary metrics merely because both are emitted under `operational-value`.
Secondary metrics are not additional independent run observations. A changing
script, unit or metric definition requires a new comparable cohort.

## Appendix B. Methodological precedents and limits

| Source | Relationship to these detectors |
|---|---|
| River, [`stats.Mean`](https://riverml.xyz/dev/api/stats/Mean/) and [drift detector usage](https://riverml.xyz/0.21.2/introduction/getting-started/concept-drift-detection/) | River illustrates updating one observation, then querying the statistic or checking a detector's `drift_detected` flag. River also supports weighted means; that does not give higher-volume runs extra weight here. No River runtime is required. |
| Apache Beam, [`CombineFn` lifecycle](https://beam.apache.org/documentation/transforms/python/aggregation/combineglobally/) | Create an empty accumulator, add inputs, merge partials, then extract output. A useful portability precedent: merge counts and sufficient statistics, not unweighted partition means. This is not a Beam pipeline; unordered merges alone cannot recover ordered alarm crossings. |
| B. P. Welford (1962), [*Note on a Method for Calculating Corrected Sums of Squares and Products*](https://doi.org/10.1080/00401706.1962.10490022); P. Pébay (2008), [*Formulas for Robust, One-Pass Parallel Computation of Covariances and Arbitrary-Order Statistical Moments*](https://www.osti.gov/biblio/1028931) | Welford gives a one-pass corrected-squares update; Pébay gives pairwise formulas for combining centered moments from disjoint partitions. These are numerical precedents, not alarm thresholds. The mean comparisons do not become variance tests or require storage of higher moments. |
| W. Hoeffding (1963), [*Probability Inequalities for Sums of Bounded Random Variables*](https://doi.org/10.1080/01621459.1963.10500830), §2 | Bounded independent observations support the implemented one-sided difference-of-means bound. Spending `alpha / (n × (n + 1))` at current eligible look `n` bounds the total over looks by `alpha` via the union bound. This does not cover arbitrary data-dependent restarts, cherry-picked baselines or simultaneous searches over many metrics. |
| A. Bifet and R. Gavaldà (2007), [*Learning from Time-Changing Data with Adaptive Windowing*](https://doi.org/10.1137/1.9781611972771.42) | ADWIN tests splits in an adaptive window and discards stale observations on a detected change. A possible future drift detector, **not** the frozen-baseline comparison; its window selection and guarantees do not transfer. |
| E. S. Page (1954), [*Continuous Inspection Schemes*](https://doi.org/10.1093/biomet/41.1-2.100) | CUSUM accumulates evidence for a sustained shift relative to a reference. A future design would need a target shift, decision boundary and run-length calibration. Current detectors neither accumulate a CUSUM nor reset one after a crossing. |
| S. R. Howard, A. Ramdas, J. McAuliffe and J. Sekhon (2021), [*Time-uniform, nonparametric, nonasymptotic confidence sequences*](https://doi.org/10.1214/20-AOS1991) | Time-uniform intervals can remain valid under repeated inspection under their stated assumptions. Mixture or stitched boundaries could improve power in a future implementation. The implemented spending rule is a simpler repeated-look bound, **not** an implementation of those confidence sequences. |

None of these sources supplies a universal acceptable grader value, minimum
number of runs, change percentage or false-alarm budget. Those are monitoring
policy choices, not properties of a running mean.
