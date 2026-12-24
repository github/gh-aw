# ADR: Align ordered UAS observations independently in Audit Diff

**Date**: 2026-12-24\
**Status**: Proposed\
**Related**: [UAS DTW v1](../src/content/docs/specs/uas-dtw-specification.md)

## Context

Two runs can use the same tools in a different order, or repeat an identical operation after a denial. Audit fingerprints summarize behavior, structural edits describe changes to code, and AgBOM describes the inventory. None provides a correspondence between execution steps. Logs and episode aggregation can identify candidate pairs, but their summaries cannot recover the missing order.

The existing trajectory IR and reference graders compare grader-specific states. They do not preserve all workflow, firewall, routing, safe-output and child relationships. The collector already normalizes engine-specific events into UAS, with optional evidence, provenance and redaction. Re-parsing each engine's native log would change that boundary.

## Decision

Share the native grader's UAS envelope. Keep exact DTW in a standard-library Go package. The adapter selects versioned projections of authorized events and returns evidence indices, never native payloads. Audit owns file validation, legacy normalization, run binding, fingerprint, inventory and network policy comparisons, and rendering. Multi-run diffs always include alignment so changes in execution order appear alongside aggregate differences. `--dtw-profile` selects a profile other than the default `full`; `--dtw-path` opts into reporting event pairs.

Use independent alignment by default. A model substitution should be distinguishable from a changed procedure. An explicitly linked shared path can answer a different question: how did secondary evidence differ at matched calls? It drops no unmatched evidence silently. Compare only compatible branches. Keep outcomes and configuration direct. Report retries and the multiset difference of security events independently, because DTW can match repeated identical operations for free.

Reuse only the raw recurrence in `trajectory-ndtw`. Keep state selection, exact 0/1 costs, limits, exponential normalization by reference length and JavaScript-compatible rounding unchanged. The [Lean correspondence model](../../specs/graders/lean/README.md) covers ten other execution graders, not reference trajectory inputs. Extending it would first require a common reference-state model and a tie-aware path relation. For now the Go matrix oracle checks the recurrence and the existing JavaScript parity tests check grader outputs; neither is a formal proof.

## Alternatives considered

Audit already uses local BM25 for [single-run evidence search](../src/content/docs/reference/audit.md#searching-session-evidence). Reuse that search to investigate a divergence, not as the local cost. It ranks events against a query using term frequencies from one run. The same event can score differently in another run, and exact repeats share one ranking document. Alignment needs comparable observations in execution order, including repeats.

Per-call embeddings as in [ETHOGRAM](https://arxiv.org/abs/2612.35583v1) would require a pinned inference implementation and additional handling of argument and result text. The authors also report weak discrimination on a software-engineering agent with few tools. Symbolic shell operations, argument shapes and result classes avoid inference but can still conflate distinct tasks. The paper's symbolic baseline merged 432 of 496 IT-Agent traces into one cluster despite strong tool-name metrics. Evaluate future catalogs against independent judgments, not just the features used for alignment.

Flattening children or joining by timestamp would invent order. One composite distance would obscure missing channels and confound independent changes. An approximate fallback would make scores depend on machine resources.

## Consequences

Only comparable profile versions, constraints and evidence populations support downstream analysis. Exact paths have quadratic worst-case storage, so Audit bounds work and reports exhaustion instead of a score. Static metadata and explicit security differences remain available. Callers must also budget projection and result storage.

Logs can select consecutive or baseline pairs. Detectors can inspect per-channel drift and explicit retries. Experiments can stratify control and treatment by task and compare routing, network and resource changes separately. CAO can compute authorized, bounded distance matrices, select medoids and evaluate clustering or novelty against held-out tasks. Catalogs, regression mining and blocking decisions remain outside the comparison library.
