---
title: Existing grader registry
description: Formulas, evidence requirements, units, and missing-data behavior for the 35 original GH-AW session graders.
---

This appendix records the **10 default and 25 opt-in built-ins** at [revision `37545ad`][registry]. All 35 use the redacted unified session; none read the repository or query a service to fill gaps. For configuration and replay, see [Graders](/gh-aw/experimental/trace-graders/).

**Reading the tables:** ↑ means higher is preferred by default; ↓ means lower. These are comparison directions, not claims about task correctness. `null` means **unavailable**, not zero. Four defaults have inclusive pass thresholds, shown below. The other built-ins have none: a finite measurement then has `passed: null`, even though its status is `pass`. A computation error is distinct from an unavailable measurement.

## Default graders

Omitted, null, or empty `graders` enables all ten. A workflow can disable any individually. Two shared inputs account for most differences between these scores:

- **Calls** are agent-phase native starts and completions, correlated within session, agent, and attempt, plus unmatched gateway calls. Recorded child calls can be included. An unfinished call, explicit failure/error status or flag, or non-null error counts as failed.
- **Requests** are agent-phase `firewall.token_usage` records if any exist, otherwise `usage.report` records. This is a phase filter, not a root-caller filter. Detection and eval usage do not count. A duration or token sum requires valid values for every selected record.

| Grader ID | Measurement and evidence | Missing data or special case | Unit / direction |
|---|---|---|---|
| `tool-success-rate` | `(calls − failed calls) / calls` | No calls → 1 | ratio ↑ ≥ 0.8 |
| `tool-failure-count` | Number of failed calls in the same population | No calls → 0 | count ↓ ≤ 5 |
| `retries` | Count of agent MCP events with a retry marker, hint, or retry/retrying message, plus harness/startup attempts numbered above 1. Per-attempt records supersede matching compatibility summaries. | No matches → 0. Native `engine.retry` records are tracked separately and do not enter this grade. | count ↓ ≤ 10 |
| `loops` | Number of adjacent equal `(session scope, tool name, arguments)` keys in the correlated call list. Object key order does not matter. | Fewer than two calls → 0; three identical calls contribute 2, whether or not they failed. | count ↓ ≤ 3 |
| `trajectory-efficiency` | Distinct tool names / calls, ignoring arguments, order, and success | No calls → 1. Measures diversity, not the shortest successful path. | ratio ↑ |
| `execution-step-count` | Number of selected request records, not assistant turns or tool calls | No request records → `null` | count ↓ |
| `execution-duration` | Sum of selected request durations; otherwise first valid agent `execution.result.durationMs` | Neither source available → `null`; observed zero is valid. Summed request time need not equal wall time. | ms ↓ |
| `working-set-rebuild-factor` | Sum of logical input tokens / peak input tokens in one request. Cache counts are not added again. | Incomplete input measurements or no positive peak → `null` | factor ↓ |
| `context-growth` | Total input **plus output** tokens / first request's input plus output tokens | Incomplete or unsafe totals, no requests, or zero first total → `null` | factor ↓ |
| `artifact-production` | Count successful `safe_output.result` records plus status-less legacy records not superseded by a canonical safe-job result of the same type. | No qualifying records → 0. Not a count of unique files, human adoption, or later value. | count ↑ |

[Default formulas][defaults] · [Session evidence and fallbacks][lookups] · [Working-set calculation][working-set] · [Default grader tests][default-tests] · [Retry accounting tests][retry-tests]

## Opt-in trajectory graders

Each ID must be enabled explicitly, directly or through its [import fragment][fragments]. The last agent-phase `trajectory.ir` supplies the trajectory. Without it, the projection still provides native agent event kinds/indexes and correlated tool calls, but it does not invent states, objectives, references, or lineage. A recognized trajectory or reference collection over 5,000 items makes the grade unavailable.

The [original ranked catalog][original-catalog] describes the proposed measures without per-grader paper citations. The tables below describe the [shipped algorithms][trajectory-code], which sometimes use different evidence: the original code-edit proposal considered lines or hunks, for example, but the implementation compares files.

### State recurrence and event diversity

The five state measures use visits in `states[]`, ordered using `firstEventIndex` when available. They do **not** reconstruct visits from `state_change` events. Let `n` be visits and `n_s` visits to state ID `s`. A recurrent point is an **ordered** pair of equal state IDs at different positions. This distinguishes counting revisits (REP), counting pairs (RR), measuring line coverage (DET/LAM), and measuring line length (TT).

| Grader ID | Measurement and evidence | Missing data or special case | Unit / direction |
|---|---|---|---|
| `state-revisit-probability-rep` | `(n − distinct state IDs) / n` | Fewer than 2 visits → `null`; no revisit → 0 | ratio ↓ |
| `recurrence-rate` | `sum(n_s × (n_s − 1)) / (n × (n − 1))` | Fewer than 2 visits → `null`; no equal pairs → 0 | ratio ↓ |
| `recurrence-determinism` | Recurrent points in diagonal runs of length ≥ 2 / all recurrent points | Fewer than 4 visits → `null`; no recurrent points → 0 | ratio ↓ |
| `recurrence-laminarity` | Recurrent points in vertical runs of length ≥ 2 / all recurrent points | Fewer than 4 visits → `null`; no recurrent points → 0 | ratio ↓ |
| `recurrence-trapping-time` | Sum of lengths of those qualifying vertical runs / number of those runs | Fewer than 4 visits → `null`; no qualifying runs → 0 | steps ↓ |
| `event-entropy-rate` | First-order conditional Shannon entropy of the next event given the previous one, divided by `log₂(alphabet size)` and clamped to [0, 1] | Fewer than 2 events → `null`; one symbol → 0 | ratio ↑ |
| `lempel-ziv-trajectory-complexity` | LZ76 incremental phrase count × `log(n)/log(alphabet size)` / `n`, clamped to [0, 1]; here `n` counts events | Fewer than 2 events → `null`; one symbol → 0 | ratio ↑ |

Both event grades use the same event sequence ordered by index (fallback: array position). Each symbol is the event kind, except `tool_call` with a nonempty string reference becomes `tool_call:<ref>`. Entropy uses adjacent pairs; LZ76 uses substrings. The LZ implementation names [Kaspar and Schuster's incremental parsing method](https://doi.org/10.1103/PhysRevA.36.842). See the [sequence tests][sequence-tests].

### Objectives, constraints, and stopping

| Grader ID | Measurement and evidence | Missing data or special case | Unit / direction |
|---|---|---|---|
| `policy-near-miss` | Unmet guard objectives / guard objectives **in one trace** containing a `safe_output` event. A whole-word description match selects checks, verification, policy, approvals, guards, confirmation, or authorization. A null/absent satisfaction index means unmet. | No objectives, matching guards, or outcome event → `null`. The event does not establish that the outcome succeeded. | ratio ↓ |
| `skill-constraint-coverage` | Covered / all configured constraints. Each regex must match a call's name/arguments or an action's type/target. Every match must avoid explicit failure, incompletion, or invalidity unless `requireSuccess: false`. | No calls/actions or no valid patterns → `null`. If any pattern is valid, malformed and unmatched constraints remain in the denominator. | ratio ↑ |
| `exploration-error` | With unmet objectives, `clamp(1 − observations / visited states, 0, 1)`. Count distinct `state_change` refs, falling back to the number of declared state records. | No objectives → `null`; all satisfied → 0. Otherwise missing states → `null`; zero observations with states → 1. | ratio ↓ |
| `exploitation-error` | With unmet objectives and at least as many observations as visited states, unused / all observations. Unused means `consumedByActionIds` absent, non-array, or empty. | No objectives → `null`; all satisfied → 0. Otherwise missing states/observations or insufficient exploration → `null`. | ratio ↓ |
| `premature-termination-gap` | Count of objectives with absent/null `satisfiedAtEventIndex` | Empty/malformed objectives or invalid index → `null`; all satisfied → 0 | count ↓ |
| `objective-coverage` | Completed / all objectives. A nonnegative safe-integer satisfaction index marks completion. | Same eligibility as termination gap: coverage = 1 − gap / objective count. | ratio ↑ |
| `evidence-saturation-stopping-lag` | Count events whose index is strictly greater than the last satisfaction index across all objectives. Counts events, not index distance or time. | No objectives, any unmet objective, invalid records/indexes, or any satisfaction event absent → `null`; none later → 0 | count ↓ |
| `dependency-order-violation-rate` | Completed dependent objectives with **any** unmet, invalid, or later prerequisite / completed dependent objectives. Each dependent counts once; ties are allowed. | No completed dependents or dependencies → `null`, as do malformed/duplicate objective IDs or unknown dependency references. | ratio ↓ |
| `grounding-accuracy` | Actions with `validAtIssueTime: true` / all issued actions, independent of whether the tool later succeeded | No actions, or any missing/nonboolean validity annotation → `null` | ratio ↑ |

[Policy, constraints, and exploration tests][policy-tests] · [Completion, dependency, and grounding tests][objective-tests]

### Evidence use and provenance

| Grader ID | Measurement and evidence | Missing data or special case | Unit / direction |
|---|---|---|---|
| `tool-output-consumption-rate` | Tool-origin observations with a nonempty string consumer ID / observations whose `sourceToolCallId` matches a tool call ID. The consumer's existence and timing are not checked. | No matching tool-origin observations → `null`; missing or malformed consumer IDs count as unconsumed. | ratio ↑ |
| `end-to-end-lineage-completeness` | Final `safe_output` events traceable to a tool or observation ID / final `safe_output` events. Walk `provenanceEdges` backwards from each output ref. | Missing graph collections, no final outputs, or any missing output ref → `null`; eligible outputs with no reachable roots → 0. | ratio ↑ |
| `action-provenance-coverage` | Consequential actions traceable to a tool or observation ID / consequential actions. Same graph walk as lineage completeness, starting at action IDs. | Missing graph collections, malformed action/flag, no consequential actions, or missing consequential action ID → `null`; no reachable roots → 0. | ratio ↑ |

Consumption tests for a direct consumer annotation; the other two allow multi-hop paths. Consumption is not the complement of `exploitation-error`, which considers **all** observations and only applies its unused-observation formula after sufficient exploration. [Consumption and provenance tests][provenance-tests]

### Reference trajectories, files, and process models

| Grader ID | Measurement and evidence | Missing data or special case | Unit / direction |
|---|---|---|---|
| `tool-wise-score` | Sum `(1 + matching fraction of expected argument keys) / 2` over the matching **tool-name prefix**, divided by full reference length. Extra arguments are ignored. No expected keys gives full argument credit. | Missing/empty reference, malformed calls, or mixed indexed/unindexed observations → `null`; valid empty observed array → 0. Extra calls beyond the reference do not reduce the score. | ratio ↑ |
| `trajectory-ndtw` | `exp(−DTW distance / reference state count)` between `reference.states` and `state_change` refs in event array order. Equal IDs cost 0; unequal IDs cost 1. | Missing/invalid reference, malformed events, or no usable state-change path → `null`. Repeating a state can have zero alignment cost. | ratio ↑ |
| `code-search-recall` | Located file resources overlapping the reference patch / distinct **reference** files | Missing/invalid patch or malformed resources → `null`; valid empty resources → 0. | ratio ↑ |
| `code-read-precision` | Distinct nonconsequential `read`/`inspect` targets in the reference patch / distinct **read or inspected** targets | Missing/invalid patch, malformed actions/targets, or no qualifying reads → `null`; no overlap → 0. | ratio ↑ |
| `code-edit-precision` | Distinct consequential `edit` targets in the reference patch / distinct **edited** targets | Missing/invalid patch, malformed actions/targets, a nonconsequential edit, or no edits → `null`; no overlap → 0. | ratio ↑ |
| `process-alignment-fitness` | Correct first tool + correct last tool + allowed adjacent transitions, divided by `(call count + 1)`. Uses `config.model` and calls sorted by unique `eventIndex`. | No model, malformed/oversized model, or empty/invalid/duplicate-indexed calls → `null`; one call still gets two boundary checks. | ratio ↑ |

File scores compare distinct paths after trimming whitespace, a leading `./`, and leading slashes. The denominator distinguishes recall from precision; none measures symbol, line, or hunk overlap. Likewise, tool-prefix credit, warped state-path similarity, and process transition checks are different notions of conformance, not aliases. [Reference and process tests][reference-tests]

## Custom IDs and metric selectors

`operational-value` is a **reserved custom ID**, not a 36th built-in. Its workflow-supplied script returns an ordered, nonempty array of unique `{id, value}` metrics. The first value is the grade; remaining values are diagnostics, not separately registered graders. The workflow defines the unit and formula; the default direction is higher-is-better. A null primary is unavailable even if a diagnostic is numeric.

An ordinary custom ID requires its own synchronous script, evidence rule, and unit; a threshold also requires a direction. It returns a finite number, `null`, or an object with such a `value`. Invalid returns and script failures are errors. Both custom forms run in the separate graders job, never in conclusion, and cannot override built-ins. `grader:<id>` and `graders.<id>.value` are two experiment selectors for the **same grade**. See the [grader specification](/gh-aw/specs/graders-specification/), [ordinary custom tests][custom-tests], and [operational-value tests][value-tests].

[registry]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/pkg/workflow/graders_config.go#L30-L70
[defaults]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trace_graders.cjs#L13-L53
[lookups]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/grader_session.cjs#L83-L346
[working-set]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/working_set_metrics.cjs#L22-L68
[default-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trace_graders.test.cjs
[retry-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/grader_session.test.cjs#L174-L315
[fragments]: https://github.com/github/gh-aw/tree/37545ada95dae24405ad7b5202c834c7bddfadd7/.github/workflows/shared/graders
[original-catalog]: https://github.com/github/gh-aw/blob/823791083c9904c5cb3f14aff4139193e95aeb1a/.github/workflows/shared/graders/README.md
[trajectory-code]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.cjs
[sequence-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.test.cjs#L1055-L1103
[policy-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.test.cjs#L53-L415
[objective-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.test.cjs#L589-L736
[provenance-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.test.cjs#L417-L587
[reference-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/trajectory_graders.test.cjs#L738-L1053
[custom-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/custom_graders.test.cjs
[value-tests]: https://github.com/github/gh-aw/blob/37545ada95dae24405ad7b5202c834c7bddfadd7/actions/setup/js/operational_value_grader.test.cjs
