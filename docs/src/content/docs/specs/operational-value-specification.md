---
title: Operational Value Report Specification
spec: true
description: Evidence, clocks, and attribution rules for a reproducible workflow value report.
sidebar:
  order: 1371
---

**Version:** 1.0.0 · **Feature status:** Experimental · **Report schema:** 1

## Measurement contract

`gh aw value` separates delivery, adoption, recorded run grades, independently measured outcomes, and attributed value. A workflow is a reporting dimension, not the unit of measurement. The owner chooses one primary metric in its native unit and fixes its eligible population, independent producer, formula, direction, baseline, sampling, lag, durability, overlap and missing-data rules. For prospective use, freeze the definition, recipe and semantic fixtures **before adoption**, with no target results or adoption decisions in the design context. Apply the same rules afterward to all eligible subjects, including negative outcomes. A digest identifies the inputs; it does not certify blindness, timing or causality. Label post-hoc designs retrospective.

## Evidence and clocks

- Match native lifecycle effects by host, repository, workflow path and delivery time. A later GitHub decision can be observed after the report cutoff. Execution or a delivery fallback is not acceptance. Missing item records do not prove zero deliveries, even when a separate run summary records a no-op.
- Read only the recorded primary `operational-value` grade of a matching completed run and attempt, selected by creation time. Preserve zero, unavailable and error; never aggregate grades into an outcome or rewrite a session. Custom grader execution belongs to the [grader job](/gh-aw/specs/graders-specification/), not the report.
- Git snapshots measure the selected first-parent history. Typed observations instead carry caller-supplied references, event and observation clocks (`at` ≤ `observed_at` ≤ report collection), subject IDs and raw values. Changed context/population, missing samples or insufficient coverage cannot establish improvement. Imported values never establish native adoption, full-window surveillance, or attributed value.
- Optional daily Git rows end at noon UTC. Each counts distinct retained human-accepted effects (daily rows stay human-only and never affect attribution) for the workflow by decision time in `(previous noon, this noon]`; the baseline includes only decisions exactly at the start instant. A positive count is a lower bound. No matching decision is unknown, not a certified zero. Do not interpolate sparse observations or infer a causal association.

## Attribution

1. Attribution policy version 1 requires exactly one matching native delivered `create_pull_request` effect for the PR, its canonical URL and run, with available GitHub-observed adoption `accepted` by merge at the exact merge time and `acceptance_kind: explicit_human` (`human_verified: true`). Version 2 also accepts `automation` only when the actor login is non-empty and `human_verified: false`; other acceptance kinds or inconsistent evidence are unproven. In either version, a delivery fallback is never acceptance. Version 2 may use GitHub PR metadata only when no matching lifecycle record exists: the same URL must be merged at exactly the window's merge time with a valid merge commit, and the recipe must pin `author_login` to verify the producer identity. An existing unmatched, ambiguous, or non-accepted lifecycle record cannot be overridden by merge metadata. Each window reports `acceptance_kind` (`explicit_human`, `automation` or `merge_record`) so a person's adoption stays separable from automated or record-less acceptance.
2. Verify a whole-PR boundary on first-parent main history: the first parent of a two-parent merge, or the parent of a linear merge from a single-commit PR. A multi-commit PR with a linear tip may be a squash or a rebase. Without proof of its full boundary, return `whole_pr_boundary_unverified`; do not measure only the final commit or infer its changed files. Report the independently established `acceptance_kind` even when the boundary is unverified. Use the same verified boundary for measurement, changed-file isolation and survival. Require comparable populations, sample minima, a mature outcome/durability/isolation window, and untouched changed files through durability. A later aggregate change without subject linkage remains descriptive.
3. Report `windows[].reason` when proof is absent. An incomplete follow-up is pending; a missing gate is unavailable. A verified zero stays zero. Sum only qualifying individual windows; `attributed_value: null` means none qualified. Complete coverage refers to this report's windows, not the workflow's entire history. Non-PR effects retain native lifecycle observations but cannot contribute to this subtotal.

## Replay and limits

Retain the evaluator version, declaration/recipe digests, Git SHA or evidence bundle, run/attempt IDs, native exports, provider observations and report JSON. Git replay still reads live PR metadata; it never fetches Git history, dispatches workflows, mutates records or executes repository code. No new collector is required by the report. Elapsed time, survival of files and temporal correlation alone do not prove the workflow caused an outcome.

Definitions, recipes and typed bundles are limited to 512 KiB each; a bundle accepts at most 1,024 observations. Grade summaries are limited to 50 MiB. The lifecycle cache is bounded to 16 MiB / 20,000 items and prunes old deliveries on write; it is not a journal. GitHub discovery fails on incomplete, changing or over-1,000-result searches. Shortening the report period need not reduce search size because neighbors must remain visible. Work is bounded per report, not indexed enterprise-wide: Git sampling scales with trend/daily dates plus merge count times sample slots (at most 1,024 per merge). See the [CLI reference](/gh-aw/reference/value/) for inputs and commands.

Reports without a recipe use window-policy version 2. Version-1 recipes retain the previous human-only adoption and workflow-overlap defaults; version-2 recipes opt into the broader adoption and changed-file-overlap defaults. A recipe's `window.version` can also pin policy version 1 or 2. Version 1 defaults to `overlap: workflow`; version 2 defaults to `overlap: changed_files`. Typed observations keep workflow overlap as their default and do not use overlap as an attribution gate.

Git and PR-metadata subprocesses accept at most 8 MiB stdout and 16 KiB stderr per call. Retained Git snapshots and changed-path lists share a 32 MiB evidence budget (including an allowance for per-snapshot and per-entry overhead); exceeding a limit fails the report rather than truncating evidence. Text search hits count toward pagination, but only exact workflow and repository run markers select producers. Changed-file lookups cover only selected merges and their possible isolation neighbors through the cutoff.
