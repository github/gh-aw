---
title: Context Research Graders
description: Measure inference context, compaction, and historical retrieval from unified sessions.
---

Context research graders are opt-in, deterministic measurements over the
redacted Unified Agent Session (UAS). They do not run models, retrieve history,
or implement compaction strategies. They have no default threshold or
optimization direction; configure both to enforce a threshold.

```aw wrap
imports:
  - github/gh-aw/.github/workflows/shared/graders/context-efficiency.md@main
  - github/gh-aw/.github/workflows/shared/graders/context-compaction.md@main
  - github/gh-aw/.github/workflows/shared/graders/historical-memory.md@main
```

Pin imports and the compiler to compatible revisions. Individual IDs can also
be enabled under `graders:`. For `post-compaction-repetition-rate` and
`post-compaction-recall-rate`, set `config.action-window` to an integer from
1 through 1000 (default 5).

## Use observed evidence

Whole-run evidence is required by default. To measure what was actually
recorded without requiring whole-run coverage, opt in per grader:

```aw wrap
graders:
  peak-context-tokens:
    config:
      evidence-mode: observed
  compaction-count:
    config:
      evidence-mode: observed
```

Observed mode uses identifiable, nonconflicting receipts with the fields each
grader needs. It does not estimate missing tokens or infer events. A measured
result has `status: observed` and reports `evidence.sampleSize`, the number of
calls or attempts used, not a coverage percentage. Maxima and nonnegative
totals are lower bounds; means, percentiles, and ratios describe only the
sample. Without usable receipts or a defined statistic, the result is
`unavailable`. For example, an observed failed compaction supports a lower
bound of zero successful compactions; no receipts do not.

Observed mode supports the graders in the tables below except
`total-conversation-tokens`, `context-growth-rate`, `actions-per-compaction`,
`post-compaction-repetition-rate`, `history-retrieval-overhead`,
`history-retrieval-redundancy-rate`, `post-compaction-recall-rate`, and
`history-retrieval-depth`. Those need whole-run evidence. On supported
graders, omit `evidence-mode` or set it to `whole-run` for the default behavior.
Observed mode does not support thresholds.

## Context efficiency

Whole-run per-call measurements require complete inference telemetry, including
compaction and other auxiliary inference. Task segment measurements use only
task calls, including independently scoped subagents, and accept task-only
coverage. Input includes cache hits and cache writes only once. The final
observed length of a call is input plus generated output.

| Grader | Measurement | Provenance |
|---|---|---|
| `peak-context-tokens` | Maximum input plus output across calls, in tokens. | Adapted from [1] §2.4.1, §5. |
| `mean-context-tokens` | Arithmetic mean inference input, in tokens. | Inspired by [1] §2.4.1, §3. |
| `p95-context-tokens` | Nearest-rank 95th percentile inference input, in tokens. | Inspired by [1] §2.4.1, §3. |
| `total-conversation-tokens` | Sum of the last measured call length in each distinct task segment, in tokens. | Adapted from [1] §2.4.1, Appendix C. |
| `context-depth-work` | Sum of `input × output + output × (output − 1) / 2` over calls, in token². | Inspired by [1] §1 and §2.5. |
| `output-weighted-context-depth` | Context-depth work divided by generated tokens, in tokens. | Inspired by [1] §1 and §2.5. |
| `context-window-utilization` | Maximum fraction of effective model capacity occupied by input plus output. | Inspired by [1] §1 and §2.4.1. |
| `context-growth-rate` | Mean signed difference between consecutive input lengths within the same task segment, in tokens per transition. | Inspired by [1] §2.4.1, §3. |

The work metrics are first-order attention-depth proxies, not estimates of
FLOPs, latency, or API charges. The former proxy-input-only definition of
`peak-context-tokens` is available as `peak-context-input-tokens`; its scope
and values are not comparable to the new peak. Previously recorded artifacts
are unchanged.

## Compaction

| Grader | Measurement | Provenance |
|---|---|---|
| `compaction-count` | Successful applied compactions. | Adapted from [1] §5, Appendix C Table 3. |
| `compaction-failure-rate` | Failures divided by all compaction attempts. | Inspired by [1] §5. |
| `compaction-overhead-ratio` | Compaction inference input plus output divided by all inference input plus output. | Inspired by [2] §4.4, §5.4. |
| `compaction-retention-ratio` | Sum of post-sizes divided by sum of pre-sizes for successful compactions. | Inspired by [1] §2.4.1, §5. |
| `compaction-tokens-reclaimed` | Sum of positive pre-to-post token reductions for successful compactions. | Inspired by [1] §2.4.1, §5. |
| `actions-per-compaction` | Completed task-tool actions divided by successful compactions. | Inspired by [1] §2.4.1, §5. |
| `compaction-summary-tokens` | Total tokens known to have been generated for compaction summaries. | Inspired by [2] §3.1, §4.4. |
| `post-compaction-repetition-rate` | Fraction of eligible actions in the following window that match an eligible action in the preceding window for that scope. | Inspired by [1] §3.1, §5. |
| `compaction-latency` | Sum of measured attempt durations, in milliseconds. | Inspired by [1] §1, §2.5, §5. |

Repetition compares canonical tool identity and deterministically ordered
arguments. Windows count completed task actions within one agent conversation;
explicit polling, retries, and history calls are excluded. This measures
potential repeated work, not forgetting caused by compaction. Windows stop at
the adjacent successful compaction. Recall counts an attempt only before the
window's final task completion or next compaction, whichever comes first.

## Historical memory

Only explicitly instrumented historical retrieval attempts qualify. Ordinary
filesystem search and repository grep do not. A hit means a successful search
found at least one match, not that the agent used it or that it was relevant.
Truncation is independent of success and match count.

| Grader | Measurement | Provenance |
|---|---|---|
| `history-retrieval-count` | Historical retrieval attempts. | Adapted from [2] §3.2, §5.4. |
| `history-retrieval-hit-rate` | Successful attempts with at least one match divided by all attempts. | Inspired by [2] §3.2, §4.4. |
| `history-retrieval-failure-rate` | Failed attempts divided by all attempts. | Inspired by [2] §3.2, Appendix B. |
| `history-retrieval-tokens` | Historical evidence tokens returned to the agent. | Inspired by [2] §3.2, §5.4. |
| `history-retrieval-overhead` | Explicitly attributed evidence tokens divided by all inference input tokens. | Inspired by [2] §4.4, §5.4. |
| `history-retrieval-redundancy-rate` | Fraction of returned evidence identifiers previously seen in the same agent conversation. | Inspired by [2] §3.2, Appendix B. |
| `history-retrieval-latency` | Sum of measured attempt durations, in milliseconds. | Inspired by [2] §5.3, Appendix F. |
| `history-retrieval-truncation-rate` | Attempts with truncated results divided by all attempts. | Inspired by [2] §3.2, Appendix B. |
| `post-compaction-recall-rate` | Fraction of successful compactions followed by a retrieval attempt in the same scope within the action window. | Inspired by [2] §3.1, §3.2. |
| `history-retrieval-depth` | Mean distance in source-local events from a retrieval to the evidence returned. | Inspired by [2] §3.2, §5.3. |

In whole-run mode, missing required telemetry, unknown cache semantics,
conflicting duplicates, and undefined denominators yield `unavailable`, not zero. All engines, including
custom engines, use the same [UAS evidence contract](/gh-aw/specs/unified-agent-session-specification/#24-context-research-evidence)
for conclusion and replay. Availability depends on what the adapter records:

| Native engine | Observations currently collected |
|---|---|
| Pi | Task inference usage, segment boundaries, and compaction starts and outcomes. A complete trace can report task segment metrics and compaction counts. Estimated sizes and aggregate summarization usage do not qualify as measured context sizes or per-call usage. |
| GitHub Copilot | Identified compaction starts and terminal outcomes, with end-to-end durations when reported. Classified per-call usage comes from native journal receipts or live SDK events, with cached input already included. These receipts do not attest whole-run coverage; local compaction estimates are not measured context sizes. |
| Claude Code and OpenCode | Identified terminal compaction receipts. These receipts do not attest that every attempt was captured. |
| Other engines | Canonical receipts from trusted instrumentation, where supplied. Aggregate usage, ordinary tool calls, and missing receipts do not establish coverage. |

The native adapters do not currently attest whole-inference, historical
retrieval, or classified action coverage. GH-AW does not implement GrepMem.

## Compare experiments

Use [parallel experiments](/gh-aw/reference/experiments/) to compare native,
threshold-based, or single-action compaction, including variants with and
without historical retrieval. The same measurements can characterize
Full-History Accumulation (FHA), End-of-Conversation Compaction (EoCC),
and Single-Action Compaction (SAC); the graders do not implement or
infer those regimes. In experiment reports, select a metric with
`grader:<id>`, for example `grader:context-depth-work`.
Experiment analysis excludes observed grades from whole-run comparisons.

Join grades from audit, logs, or existing Central Agentic Ops consumers by
repository, workflow, run, and attempt. Keep recorded and replayed grades
distinguishable and compare evidence coverage across arms. Keep observed
results separate from whole-run grades, and retain interpretation and sample
size when analyzing observed results. Evaluate task
success first, then compare operational value, observed AI credits,
wall-clock duration, tool activity, repeated actions, and errors. Less context
is not necessarily better; the objective is successful work at lower cost.

Replay uses the same computation on saved UAS evidence. For example, with
the grader enabled in `context-experiment`:

```bash
cat aw_session.jsonl | gh aw graders run context-experiment context-depth-work
```

## Academic references

**[1]** Peter Belcak, Saurav Muralidharan, Jindong Jiang, Yonggan Fu,
Wonmin Byeon, Hanrong Ye, Ryan Angilly, Ali Taghibakhshi, Shih-Yang Liu,
Siru Ouyang, Greg Heinrich, and Pavlo Molchanov. *You don't need long
context*. NVIDIA technical report, November 3, 2026.
[arXiv:2611.05306v1](https://arxiv.org/abs/2611.05306v1);
[full text](https://arxiv.org/html/2611.05306v1);
[PDF](https://arxiv.org/pdf/2611.05306v1);
[DOI](https://doi.org/10.48550/arXiv.2611.05306).
The report directly measures peak and total conversation length, compaction
counts, task accuracy, and hardware inference behavior. The adapted GH-AW
metrics use different populations or boundaries; the inspired metrics are
new operational estimators, not published measurements.

**[2]** Ziyan Yang, Taiwei Shi, and Jieyu Zhao. *Forget Freely, Grep Later:
Lossless, Index-Free Memory for Long-Horizon LLM Agents*. University of
Southern California, November 18, 2026.
[arXiv:2611.25123v1](https://arxiv.org/abs/2611.25123v1);
[full text](https://arxiv.org/html/2611.25123v1);
[PDF](https://arxiv.org/pdf/2611.25123v1);
[DOI](https://doi.org/10.48550/arXiv.2611.25123).
The paper measures benchmark accuracy, processed model tokens, and LLM
calls, and reports grep call volume and episode runtime. Those measures are
not per-retrieval hit, relevance, or recovery rates.
