---
description: Reduce PR cost and latency subject to measured regression recall.
---

# Continuous CI optimization

Author one scheduled AW like `ci-coach`: deterministic preflight, compact evidence, read-only agent proposes and evaluates policies. Keep PR planning and independent audits in ordinary CI, no LLM. Propose missing components separately. Adapt [research methods](#research-map), never import savings or thresholds.

## Discover before selecting

Trace workflow DAG, reusable calls, matrices, runner pools, required checks, merge queue, path filters, test runners, build graphs, coverage, reports, artifacts, caches and selectors. Map setup, fixtures, ordering and environment differences. Choose the finest observable, independently runnable unit per check: workflow, job, matrix cell, suite, test or dependency-aware test. Name actual paths and commands. Missing telemetry: propose instrumentation PR first; run all.

## Index observations

Follow [trusted indexing](index-search.md). Deterministic `jobs.index` publishes on trusted default branch only; `jobs.agent.needs: [index]`. Agent and PRs read validated immutable snapshots. Verify provenance. PR/fork inputs and artifacts are untrusted data: no privileged execution, secrets or shared writes. Ingest deltas by cursor; rebuild on gaps. Bound retention; map renames, expire stale identities and edges. Deduplicate reruns by revision/check/unit/environment; retain attempts.

- Base/head SHA, changed files, renames, churn, co-changes; workflow/job/step/matrix, runner class, queue time, setup cost, dependencies, coverage.
- Stable test ID, suite, duration, outcome, retries, policy version, execution probability and reason. Parse available Go JSON, JUnit XML, TRX, TAP, Jest/Vitest, pytest, Playwright or native equivalents.
- Preserve unknown, skipped, cancelled and missing separately; never count skips as passes. Normalize failure signatures; compare base and retries to separate regressions, flakes, infrastructure and pre-existing failures.

## Compete on marginal value

Try in order: balance shards by predicted duration; prioritize failures; shorten critical path; reuse setup; investigate duplicates; dependency-aware selection; predictive selection; budgeted downstream testing. Preserve constraints and inventory.

- Cold: rank by Git source/test co-edits (relevance, not failures), naming, directory distance and module boundaries. Trace transitive reverse dependencies, existing coverage/impact maps or dynamic file checksums; unobserved paths remain uncertain.
- History: estimate commit and per-test risk. Smooth file x suite regression rates over labeled executions toward suite rates; take max over changed files. Compare recency, frequency, exposure and ownership diversity. Measure directional co-failure and unique catches on joint runs; shared outages never prove redundancy. Require support, uncertainty bounds and expiry.
- Compare cutoff plus top-k per PR, build then test selection (run on predictor disagreement), downstream call-graph distance/fan-out under budget. Try gradient-boosted trees on changed-file bags and cross-file interactions only with ample labels and measured gain over simple baselines.
- Seed S with mandatory tests. Repeatedly add to S the test maximizing `sum(severity * P(test catches regression AND S misses it | change, environment)) / incremental cost`. Use joint outcomes by failure cluster. Compare execution + triage vs missed-regression cost including delay. Sweep budgets for cost/recall frontier.
- Simulate parallel DAG with shared setup/fixtures, scarce runners, queues and environment coverage. Charge agent, indexing, prediction and audits. Measure developer wait separately from summed durations.

## Replay before proposing

Identify bottleneck. Predeclare falsifiable hypothesis, local recall floors, sample minimum and benefit target. Split chronologically: training, tuning, untouched validation. Walk forward each PR: reconstruct then-known inventory, graph and features; fit only on earlier completed observations. Freeze plan before revealing outcomes. Compare compute, latency and misses against incumbent CI, observable run-all, equal-cost random, recent failures, static paths and simple associations.

Include retired tests and failed/cancelled runs. Selected history is censored: use complete independent runs or inverse probability weighting with known positive support at the measured unit. Never train on predictions or infer unseen outcomes. Report gaps, counts and PR-level confidence bounds; zero faulty PRs means unknown recall. Reject unsafe or unsupported policies before comparing savings. Never gate on accuracy or APFD (ordering, not safe suppression).

## Grade and monitor

- Faulty PR recall = faulty PRs with any regression caught / all faulty PRs. Also grade individual regression and unique cluster recall, severity-weighted misses, time to first actionable failure, P50/P95 validation latency, runner minutes, net cost saved, calibration and prediction overhead.
- Compute CI metrics in deterministic jobs. Reuse built-in session graders; for recorded run evidence only use `graders.operational-value.script` in the graders job (ordered `{id,value}`, primary first, missing `null`; no I/O). Replay comparable numeric grades via `gh aw logs WORKFLOW --detector CONFIG.json`.
- Detect recall loss, unseen failure links, model drift, stale history, inventory drift, rising flakes, selection concentration/starvation, missing telemetry and audit disagreement. Alert, revert to full suite automatically and recommend rollback.

## Activate by independent review

Observe -> shadow (log plan, run existing suite, measure counterfactual misses) -> prioritize (run all) -> selective -> adaptive (repeat replay and maintainer review, never self-approve). Suppress only if validation and shadow recall lower bounds meet reviewed floors. Require independent randomized full-suite PR audits on the same SHA and periodic full runs; log propensities before execution and explore rare tests.

Use deterministic planner and reviewed policy from trusted base only. Log planned vs executed IDs and reasons. Run full suite on maintainer override, missing/invalid/stale policy or index, planner error, new or unknown tests, unsupported changes, CI/test infrastructure edits, unresolved dependencies, drift or insufficient confidence. Preserve required checks, `merge_group` semantics and protected suites. Only executed results decide checks. Fail closed if required results are missing. Never weaken assertions, hide failures or report predictions as results.

## Close the loop

Use [experiments](experiments.md) for coach variants, not PR sampling. Append dataset fingerprint, model/policy version, config, seed, baseline, metrics, uncertainty and decision to a versioned [ledger](ledger.md). Monitor deployment against audits. Derive positive and adversarial [evals](evals.md) per intent.

Use [safe outputs](safe-outputs.md): draft `create-pull-request` with narrow `allowed-files`, one measurable change. Require hypothesis, checks/unit, window and sample sizes, baseline vs candidate metrics, representative misses, bounds, blind spots, estimated net savings, shadow/audit plan, replay commands and rollback procedure. `noop` for evidenced no opportunity; `report_incomplete` for missing evidence. Run `gh aw compile <workflow-id>`; inspect lock, permissions and fallback paths.

<!-- instruction-prefix-end -->

## Research map

- [FastLane](https://www.microsoft.com/en-us/research/wp-content/uploads/2018/12/PID5783051.pdf): commit risk, conditional test rules, elapsed-time outcome prediction. Use timing for scheduling, not early termination.
- [Facebook PTS](https://arxiv.org/abs/1810.05286): calibrate cutoff for test recall, top-k for faulty changes; de-flake labels.
- [Microsoft Data-driven Test Selection](https://www.microsoft.com/en-us/research/publication/data-driven-test-selection-at-scale/): language-independent TF-Max; run weakly supported pairs. Compute savings need not shorten PR turnaround.
- [T-TS](https://arxiv.org/abs/2509.10279) / [benchmark](https://github.com/trndcenter/t-ts-benchmark): boosted trees, changed-file bags, nearest-file features; validate directory locality.
- [Co-evolution](https://arxiv.org/abs/2611.18574): learn from mixed code/test commits; misses unedited relevant tests.
- [HybridCISave](https://fservant.github.io/papers/2023-TOSEM.pdf): build classifier then unanimous test skips; agreement can share blind spots.
- [THEO](https://www.microsoft.com/en-us/research/publication/the-art-of-testing-less-without-sacrificing-quality/): price false alarms and escape delay; assumes later retest.
- Google [downstream ranking](https://research.google/pubs/regression-test-selection-at-scale-2/): graph features under fixed budget still miss breakages. [Transitions](https://research.google/pubs/assessing-transition-based-test-selection-algorithms-at-google/): sparse transitions weaken recency; compare trigger and author counts.
- [Ekstazi](https://users.ece.utexas.edu/~gligoric/papers/GligoricETAL15Ekstazi.pdf): rerun on changed file dependencies; traces cover observed accesses only.
