# Workflow Health Manager — 2027-01-02 (metrics snapshot 2027-01-02T02:42:43Z)

## Run 2027-01-02 (current)

- Snapshot 2027-01-02T02:42:43Z (metrics/latest.json). Top-level collection_window 2027-01-01T02:42:43Z to 2027-01-02T02:42:43Z, but only 0.77h was covered (1 run-list page, 100 sampled runs, created-date filter ignored). `collection_status: partial`. Counts are lower bounds.
- Inventory 384 executable, 384 lock files. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Measured 384, unavailable 0. Tiers (sum 384): Healthy 6, Warning 0, Critical 1, Low-sample 14, Inactive 363.
- Totals: 37 runs, 34 executed (28 successful, 6 failed), 3 skipped, 0 action-required. Success on executed 82.4%.
- Healthy: aw-failure-investigator 2/2, daily-action-setup-security-audit 2/2, daily-regression-audit-kiro 3/3, daily-trajectory-grader-implementer 2/2, issue-monster 3/3, pr-specification-reviewer 5/5.
- Critical: pr-sous-chef 0/3 (command-triggered, activated runs only). #92312 open. Status comment NOT posted: add_comment rejects schedule-triggered runs without a configured target. #93159 closed NOT_PLANNED.
- Trends unavailable. The window is partial (0.77h) and not comparable with 24h dashboards. Do not describe the change from 2027-01-01 as a regression or recovery.
- Main CI `ci.yml` RED on head 5310ffc08: 4 consecutive failures, latest 2027-01-02T04:10Z (run 53246342558), at "Validate latest release alignment". Tracker #94900 was closed NOT_PLANNED 2027-01-01T06:45Z by expiry. Structural root cause: ci.yml lines 83–98 compare stable latest releases (gh-aw v1.4.8 stable, v1.5.x prereleases; gh-aw-actions v1.2.2). New P1 filed this run.
- scooby-doo-producer: 4 consecutive scheduled failures, latest 2027-01-02T04:16Z (run 53246992829). Failing steps: "Prepare scooby-snack issue work" and "Process trusted work queue controls". #93263 was closed NOT_PLANNED 2027-01-02T00:47Z by expiry. Snapshot shows 0/1 executed (Low-sample). New P1 filed this run.
- squad-game-planner: 0 executed in this partial window. Live dispatch failures on 2027-01-01 (runs 53137719944, 53136396424). Covered by open #95237. Root cause unverified.
- Retired as trackers: #94900 and #93263 (both closed by expiry, not fixes).
- Dashboard issue filed for this run (material delta).

## Run 2027-01-01 (previous)

- Snapshot 2027-01-01T02:47:13Z (metrics/latest.json). Window 2026-12-31T02:47:13Z to 2027-01-01T02:47:13Z (24h). `collection_status: partial`, github_api_fallback. Run logs return HTTP 403 (DIFC), so root causes are unverified.
- Inventory 384 executable, 384 lock files. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Measured 384, unavailable 0. Tiers (all 384): Healthy 58, Warning 1, Critical 9, Low-sample 189, Inactive 127.
  - Non-command (316): Healthy 57, Warning 1, Critical 8, Low-sample 145, Inactive 105.
  - Command-triggered (68, activated runs only): Healthy 1, Critical 1, Low-sample 44, Inactive 22. Skipped runs are command gating (expected).
- Totals: 994 runs, 833 executed (586 successful, 247 failed), 128 skipped, 33 action-required. Fleet success 70.3%.
- Critical non-command: scooby-doo-producer 0/24 (#93263, Cluster A), eslint-monster 0/9 and eslint-refiner 0/9 (#88854), pr-triage-agent 0/4 (#90203), daily-squid-image-scan 1/3 (#93519), issue-triage-agent 1/3 (#94902), daily-credit-limit-test 1/2 (#95180), squad-game-planner 1/3 (new P1 this run). Warning: eslint-miner 2/3.
- Critical command-triggered: pr-sous-chef 5/128 activated (#92312, #93159).
- Main CI `ci.yml` red on head e68eb75e5 (latest 2027-01-01T04:10:35Z) at release alignment. Tracked by #94900 (open). #93601 and #94236 were closed by expiry, not fixed.
- scooby-doo-producer latest schedule run 53087415031 (2027-01-01T04:17Z) failed at "Prepare scooby-snack issue work". Still covered by #93263.
- squad-game-planner: activation fails at "Save agent config folders for base branch restoration" (runs 52963728402 and 52962029540). Earlier grouped P1 #93896 closed NOT_PLANNED 2026-12-29 by expiry. New P1 filed this run.
- Trends: 7- and 30-day rates unavailable. Daily snapshots 12-25 to 12-31 are partial and lack per-run totals. Prior dashboard cohort is non-comparable.
- #94375 (cancelled counted as failed) closed NOT_PLANNED 2026-12-31 with no fix. metrics-collector.md still counts cancelled as failed (lines 316, 380). Treat changeset, firewall-escape, and smoke-gemini 0% rates as unverified.
- Dashboard issue published for this run.

## Run 2026-12-31 (previous)

- Snapshot 2026-12-31T02:43:29Z (metrics/latest.json). Window 2026-12-30T02:43:29Z to 2026-12-31T02:43:29Z (24h). `collection_status: partial`, github_api_fallback. Run logs return HTTP 403 (DIFC); job and step conclusions via `gh run view --json jobs` are readable.
- Inventory 384 executable, 384 lock files, 0 missing. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Measured 384, unavailable 0. Totals: 975 runs, 795 executed (566 successful, 229 failed), 163 skipped, 17 action-required. Success on executed 71.2%.
- Tiers (sum 384): Healthy 63, Warning 2, Critical 11, Low-sample 118, Inactive 190.
- Non-command tiers (316): Healthy 56, Warning 2 (daily-tlc-test-expert 2/3, jsweep 2/3), Critical 10, Low-sample 114, Inactive 134.
- Command-triggered tiers (68, YAML `on:` parse, activated runs only; skipped runs are command gating, expected): Healthy 7, Critical 1 (pr-sous-chef 5/128), Low-sample 4, Inactive 56. The earlier regex cohort of 70 wrongly included jsweep (its `command:` is an LSP setting).
- Comparison with the 12-30 dashboard (#94611): non-comparable (different cohort and tier method). Trends unavailable; daily snapshots 2026-12-23 to 2026-12-30 are all partial.
- Main CI: RED. Five consecutive runs on 143f3d381 (latest 2026-12-31T04:10:48Z) fail at Validate latest release alignment / Compare latest releases. ci.yml requires the latest gh-aw and gh-aw-actions releases to match and be stable. gh-aw has no stable latest (v1.5.x are prereleases); gh-aw-actions latest is v1.2.2. New untracked P1s filed this run: main CI release alignment and issue-triage-agent (1/3, no tracker). #93601 and #94236 were closed by expiry, not fixed.
- #94610 (12-30 grouped P1): daily-graft-intelligence 2/2, daily-spdd-spec-planner 2/2, daily-workflow-security-model 2/2, spec-extractor 3/3, and enterprise-docs-audit 2/2 are healthy at 2 to 3 executed runs (weak signal). smoke-copilot-auto is Inactive (0 executed, 1 skipped). squad-game-planner 1/3 and issue-triage-agent 1/3 remain Critical. issue-triage-agent's latest dispatch run 52774541412 fails at Execute Pi CLI.
- eslint-monster and eslint-refiner 0/9 each. Latest failing steps: monster "Run ESLint factory pre-check" (run 52716439579), refiner "Restore legacy and immutable Claim memory read-only" (run 52716419336). Run conclusions are failure, not cancelled. The earlier shared safe_outputs attribution for refiner is stale. #88854 not updated this run (schedule-run comment target limits); status recorded here.

## Run 2026-12-30 (superseded)

- Snapshot 2026-12-30T02:44:47Z (metrics/latest.json). Window 2026-12-29T02:44:47Z to 2026-12-30T02:44:47Z (24h). `collection_status: partial`, github_api_fallback. Run-list and run-log reads return HTTP 403 (DIFC), so root causes are unverified hypotheses.
- Inventory 384 executable, 384 lock files, 0 missing. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Measured 384, unavailable 0. Totals: 2,178 runs, 1,276 executed (783 successful, 493 failed), 845 skipped (544 on command-triggered workflows), 57 action-required. Success on executed 61.4%.
- Tiers (sum 384): Healthy 72, Warning 5, Critical 45, Low-sample 139, Inactive 123.
- Non-command tiers (316): Healthy 64, Warning 4, Critical 18, Low-sample 127, Inactive 103.
- Command-triggered tiers (68, activated runs only; skipped runs are command gating, expected): Healthy 8, Warning 1, Critical 27, Low-sample 12, Inactive 20.
- Non-command Critical, tracked: eslint-monster 0/9 and eslint-refiner 0/9 (#88854); scooby-doo-producer 1/24 (#93263); pr-triage-agent 0/4 (#90203); issue-triage-agent 1/3 (#94237); daily-security-observability 1/3 and daily-squid-image-scan 1/3 (#93519); smoke-claude-dynamic 1/2 (#94517); smoke-codex-routed 1/2 (#94220).
- Non-command Critical, metric defect suspected: changeset 0/9, firewall-escape 0/9, refiner 0/9. Cancelled runs are counted as failed (metrics-collector.md lines 316, 380), tracked by #94375. Not confirmed execution failures.
- Non-command Critical, untracked (grouped P1 this run): daily-graft-intelligence 1/3 (was 2/2 on 12-29), daily-spdd-spec-planner 1/2, daily-workflow-security-model 1/3, spec-extractor 1/3, squad-game-planner 1/3, smoke-copilot-auto 0/2.
- Correction: enterprise-docs-audit is Warning (2/3 today), not Critical. #94237 still lists it as Critical; that title is stale.
- Command-triggered Critical: pr-sous-chef 4/121 (#92312, #93159) and 26 smoke-* workflows at 0 to 1 successful of 6 to 11 activated runs. Tracked only as the smoke group issues.
- Main CI: #94236 (release alignment) is open. Not re-verified this run because run APIs return 403.
- Trends: 7-day and 30-day unavailable. Daily snapshots 2026-12-23 to 2026-12-30 are all `partial`, cohorts 383 to 384, so they are not comparable. Day-over-day aggregate: executed 1,200 to 1,276, successful 719 to 783. Not a trend.

## Run 2026-12-29 (superseded)

- Window 2026-12-28T02:55:34Z to 2026-12-29T02:55:34Z (24h). `collection_status: partial`, github_api_fallback. Run logs return HTTP 403 (DIFC), so root causes are unverified hypotheses.
- Inventory 384 executable, 384 lock files, 0 missing. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Totals: 1,137 runs, 879 executed (632 successful, 247 failed), 191 skipped, 67 action-required. Success on executed 71.9%.
- Tiers (sum 384): Healthy 58, Warning 3, Critical 11, Low-sample 137, Inactive 120, Command gating (expected) 55. Command-activated sub-tiers inside the totals: Healthy 5, Critical 1 (pr-sous-chef 6/119), Warning 2, Low-sample 5.
- Non-command Critical (10): enterprise-docs-audit 1/2, issue-triage-agent 1/3, eslint-monster 0/9, eslint-refiner 0/9, scooby-doo-producer 1/24, pr-triage-agent 0/4, daily-security-observability 1/3, daily-squid-image-scan 1/3, spec-extractor 1/3, squad-game-planner 1/3.
- Non-command Warning: ai-moderator 8/13 (action-required gating). daily-workflow-security-model is now 2/2 (Healthy at 2 executed, one window only).
- Correction: eslint-monster and eslint-refiner were Critical (0/9), not Warning. The dashboard issue text placed them under Warnings in error; this corrects the record.
- Main CI red: "Validate latest release alignment" failed in 4 consecutive runs on head 07f5e7d64 (latest run 52447770682). Tracker #93601 was closed NOT_PLANNED by `expires: 1d`. A new P1 tracker was filed for this run.
- Untracked Critical enterprise-docs-audit and issue-triage-agent: new grouped P1 filed this run.
- Trends: 7-day and 30-day unavailable. Daily snapshots 2026-12-22 to 2026-12-29 are all `partial` with cohorts 383 to 384, so they are not comparable.
- Safe-output limits: `add_comment` cannot target a schedule-run item without an explicit target config. #93896 could not be updated from this run; its scope change is recorded in the dashboard and here.

## Run 2026-12-28 (superseded)

- Snapshot 2026-12-28T02:46:16Z (metrics/latest.json). Window 2026-12-27T02:40:19Z to 2026-12-28T02:40:19Z (24h). `collection_status: partial`, github_api_fallback. Run logs unavailable, so root causes are unverified.
- Inventory 384 executable, 384 metrics records, 384 lock files, 0 missing. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Totals: 908 runs, 787 executed (527 successful, 260 failed), 99 skipped, 22 action-required. Success on executed 67.0%.
- Tiers (sum 384 = measured, 0 unavailable): Healthy 47, Warning 3, Critical 11, Low-sample 153, Inactive 141, Command gating (expected) 29. Command-activated sub-tiers (inside the totals): Healthy 1, Critical 1 (pr-sous-chef 5/134), Low-sample 37.
- Non-command Critical (10): eslint-monster 0/9, eslint-refiner 0/9, scooby-doo-producer 1/24, pr-triage-agent 0/4, ai-moderator 2/4, daily-security-observability 1/3, daily-squid-image-scan 1/3, daily-workflow-security-model 1/3, squad-game-planner 1/3, spec-extractor 1/2.
- Non-command Warning: auditor 15/24, docs-noob-tester 2/3, eslint-miner 2/3.
- Trends: 7-day and 30-day unavailable. Daily snapshots 2026-12-13 to 2026-12-28 are all `partial` with cohorts 379 to 402, so they are not comparable.
- Expiry closures are not fixes: #93328 (scooby-doo-producer and pr-triage-agent P1) closed NOT_PLANNED 2026-12-27T06:42Z by `expires: 1d`. #93330 closed the same way. The `expires: 1d` setting at workflow-health-manager.md line 28 is still in place. Recommendation only: remove it from P1 tracker creation (source change, then make recompile). Not changed in this run.
- Main CI red: `Validate latest release alignment` (step `Compare latest releases`) fails on the latest runs at head 35bed6a23, including run 52222385855 at 2026-12-28T04:12Z. Tracked by #93601 (open).
- Open trackers verified: #88854 (eslint P1), #90203 (pr-triage request rejected), #93263 (scooby driver_exit), #93519 (daily security-observability and squid-image-scan), #92435, #92312, #93159.
- Untracked Critical, filed as one grouped P1 this run: squad-game-planner 1/3, spec-extractor 1/2, daily-workflow-security-model 1/3, ai-moderator 2/4 (8 action-required runs are approval gating).

## Run 2026-12-27 (superseded)

- Snapshot 2026-12-27T02:39:37Z. Window 2026-12-26T02:39:37Z to 2026-12-27T02:39:37Z (24h). `collection_status: partial`, github_api_fallback, 23 API pages, logs_batches 0. Run logs HTTP 403 (DIFC), so root causes are unverified.
- Inventory 384 executable; 384 lock files present (verified by file check). Compile validation unavailable (install-only output).
- Totals: 1,355 runs, 858 executed (578 successful, 280 failed), 469 skipped, 28 action-required. Success on executed 67.4%.
- Tiers (sum 384 = measured, 0 unavailable): Healthy 54, Warning 2, Critical 28, Low-sample 99, Inactive 165, Command gating (expected) 36. Command/mention set 68 (parsed from frontmatter `on:` as YAML boolean key). Command-activated tiers: Healthy 4, Warning 1, Critical 18, Low-sample 9.
- Non-command Critical: changeset 0/3, daily-credit-limit-test 0/2, eslint-monster 0/9, eslint-refiner 0/9, firewall-escape 0/2, pr-triage-agent 0/4, scooby-doo-producer 2/24, daily-security-observability 1/3, daily-squid-image-scan 1/3, squad-game-planner 1/3.
- Non-command Warning: spec-extractor 2/3.
- Trends: 7-day and 30-day unavailable. All daily snapshots 2026-12-12 to 2026-12-27 are `partial`, cohorts 378 to 402, so they are not comparable.
- Main CI RED (corrects the AP 12-26 note that main was green at 820fa68dd). Latest 8 main CI runs all failed. `Validate latest release alignment` failed on the latest 4 (heads 689209a7e and 0bb1901d0; run 52054960404 at 04:10Z). #92981 was closed NOT_PLANNED 2026-12-26T06:42Z by expiry. New P1 filed this run: #93601.
- Expiry closures are NOT fixes: the create-issue `expires: 1d` setting closes P1 trackers within a day. #92981, #92604, #92607, #90302, #92074, #91035 were all closed this way. Recommendation: remove `expires` from P1 tracker creation in workflow-health-manager.md (source change, then make recompile). Not changed in this run.
- Open trackers verified this run: #93328 (scooby-doo-producer and pr-triage-agent P1, re-filed 12-26), #93519 (novel daily clusters: security-observability and squid-image-scan), #88854 (eslint P1, open, basis 0/9 still current), #92312 and #93159 (pr-sous-chef), #93263 (scooby driver_exit), #90203 (pr-triage request rejected), #92435 (agent-job CLI failures), #93486 and #93544 (ponytail-reviewer reported incomplete).
- Untracked as P1: squad-game-planner (1/3), changeset (0/3), firewall-escape (0/2), daily-credit-limit-test (0/2, #93438 is a report_incomplete notice only). Listed as follow-up in the dashboard.
- Dashboard filed as a new issue for 12-27. Prior dashboard #93330 (12-26) referenced #92981 as open. That is stale.

## Run 2026-12-26 (superseded)

- Window 2026-12-25T02:39:02Z to 2026-12-26T02:39:02Z (24h). `collection_status: partial`, github_api_fallback, logs_batches 0. Run logs HTTP 403 (integrity filter), so root causes are unverified.
- Inventory 384 executable; 384 lock files present. Compile validation unavailable (install-only output).
- Totals: 1,317 runs, 891 executed (608 successful, 283 failed), 398 skipped, 28 action-required. Success on executed 68.2%.
- Tiers (sum 384 = measured, 0 unavailable): Healthy 69, Warning 3, Critical 15, Low-sample 170, Inactive 105, Command gating (expected) 22. Command/mention set 67.
- Critical: pr-sous-chef 5/130 (command-activated), scooby-doo-producer 0/24, eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, smoke-copilot-arm 0/2 of 6 executed, daily-go-test-parallelizer 4/12, design-decision-gate 4/8, and 1/2 to 1/3 for daily-security-observability, daily-squid-image-scan, issue-triage-agent, spec-extractor, squad-game-planner, daily-credit-limit-test, smoke-pi.
- Warning: eslint-miner 2/3, jsweep 2/3, pr-specification-reviewer 7/10.
- Trends: 7-day and 30-day unavailable. Daily snapshots 2026-12-13 to 2026-12-26 are all `partial` with different cohorts, so they are not comparable.
- Main CI red: `Validate latest release alignment` (step `Compare latest releases`) on the latest 3 main runs at head dfaac7993 (51894849523 at 2026-12-26T04:10Z). Tracker #92981 (open, filed 12-25).
- Expiry closures are NOT fixes: #92604 and #92607 (scooby-doo-producer and pr-triage-agent P1s) and #92605 and #92608 closed NOT_PLANNED at 2026-12-25T06:44Z by `expires: 1d`. Both workflows still fail. Grouped P1 re-filed this run for scooby-doo-producer and pr-triage-agent.
- Root-cause trackers, verified open this run: #93263 (scooby-doo driver_exit), #90203 (pr-triage request rejected), #92435 (agent-job CLI failures). #90228 closed NOT_PLANNED 2026-12-25T20:08Z (not a fix). #92312 and #93159 open for pr-sous-chef.
- Dashboard issue filed: "Workflow Health Dashboard - 2026-12-26".
- Metric caveat: the collector counts `cancelled` as failed. Root causes are hypotheses until run logs are available.

## Run 2026-12-25 (superseded)

- Run 51724711496 (actor pelikhan). Window 2026-12-24T02:45:59Z–2026-12-25T02:45:59Z (24h). `collection_status: partial`, github_api_fallback. Run logs HTTP 403 (DIFC).
- Inventory 384 executable; 384 lock files present. `compile-validate.txt` is install-only, so compile validation is unavailable.
- Totals: 1,993 runs, 1,231 executed (913 successful, 318 failed), 635 skipped, 127 action-required. Success on executed 74.2%.
- Tiers (sum 384 = measured): Healthy 53, Warning 6, Critical 16, Low-sample 127, Inactive 128, Command gating (expected) 54. Command/mention set 67 (top-level `on:` parse).
- Critical: pr-sous-chef 5/129 (command-activated), ponytail-reviewer 20/37, scooby-doo-producer 0/24, daily-go-test-parallelizer 3/11, eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, and 1/3 or 1/2 for daily-graft-intelligence, daily-security-observability, daily-squid-image-scan, eslint-miner, issue-triage-agent, squad-game-planner, workflow-normalizer, daily-credit-limit-test, front-page-copy-guard.
- Warning: test-quality-sentinel 27/40, avenger 19/24, code-health-contracts 3/4, daily-tlc-test-expert 2/3, enterprise-docs-audit 2/3, typist 2/3.
- Trends: 7/30-day unavailable (daily snapshots 12-20 to 12-25 partial). Not comparable to 2026-12-24 (window, cohort, tier method). No regression or recovery claim.
- Main CI red: `Validate latest release alignment` on the six latest runs at head `2cf67782e` (run 51722395488). #91035 and #92074 are closed without a fix. New P1 filed this run.
- Open trackers: #90228 and #92312 (pr-sous-chef), #90302 (ponytail-reviewer), #92604 (scooby-doo-producer P1), #92607 (pr-triage-agent P1), #92605 (security-review P1, 0 runs in window), #88854 (eslint P1), #92608 (dashboard 12-24). #92604, #92605, #92607, #92608 carry `expires: 1d` and expire 2026-12-25T04:47Z.
- Unverified: all root causes (logs 403). add_comment and update_issue are limited to the triggering target on schedule events, so trackers were not commented.

## Run 2026-12-24 (superseded)

- Run 51509367656 (actor pelikhan). Window 2026-12-23T02:41:00Z–2026-12-24T02:41:00Z (24h). `collection_status: partial`, github_api_fallback. Run logs HTTP 403 (DIFC).
- Inventory 384 executable; 384 lock files present (file existence). `compile-validate.txt` is install-only, so compile validation is unavailable.
- Totals: 3,173 runs, 1,636 executed (1,337 successful, 299 failed), 1,375 skipped, 162 action-required. Overall success 81.7% on executed.
- Tiers (sum 384 = measured): Healthy 67, Warning 4, Critical 16, Low-sample 170, Inactive 105, Command gating (expected) 22. Command/mention workflows (68, parsed from YAML `on.slash_command`) use activated runs only: Healthy 7, Warning 1, Critical 2, Low-sample 36.
- Trends: 7-day and 30-day unavailable. Daily snapshots 2026-12-01 to 2026-12-24 are all partial, cohorts 371–402; 12-03 and 12-04 are missing.
- Not comparable to 2026-12-23 (different window, cohort 383 vs 384, command-activated tiering).
- Main CI red: `Validate latest release alignment` fails on run 51508927894. gh-aw latest v1.4.8 vs gh-aw-actions latest v1.2.2. Tracked by #92074 (open).
- #91630–#91633 were closed NOT_PLANNED 2026-12-23T05:14Z after expires markers (04:52Z). This is expiry, not triage. Their workflows still fail. New P1 trackers were filed 2026-12-24 (see next line).
- scooby-doo-dispatcher (#91632 basis) has no workflow file and no metrics entry now. Untracked Critical: scooby-doo-producer 0/19, P1 filed 2026-12-24 (number not yet confirmed). Replacement P1s also filed for security-review 0/3 (for #91631) and pr-triage-agent 0/4 (for #90720). The daily 1/3 cluster is intermittent and has no P1 this run.
- pr-sous-chef 71/128 (command-activated Critical), failing again 12-24; tracked by #90228 (open).
- Unverified: all root causes (logs 403). ECANCELED attribution stays retired.

## Run 2026-12-23 (superseded)

- Run 51247286541 (actor pelikhan). Window 2026-12-22T02:41:15Z–2026-12-23T02:41:15Z (24h). `collection_status: partial`, github_api_fallback.
- Inventory 383 executable, 383 lock files. Totals: 5,425 runs, 2,092 executed (1,172 successful, 920 failed), 3,134 skipped, 199 action-required.
- Tiers (sum 383): Healthy 38, Warning 6, Critical 36, Low-sample 119, Inactive 114, Command gating (expected) 30. Command-activated tiers: Healthy 3, Warning 1, Critical 32, Low-sample 4.
- Trends: 7-day and 30-day rates unavailable (no comparable daily series verified). Not comparable to 2026-12-22 (different window and cohort).
- Main CI red: `Validate latest release alignment` fails on every checked run (latest [§51245527948]). Latest stable tags differ: gh-aw v1.4.8, gh-aw-actions v1.2.2. New P1 created this run. ECANCELED attribution (#91630) is stale: the debug-playbook row exists at HEAD `08902bb`, and the guidance-tests step passes. A correction to #91630 failed (safe-output `update_issue` is limited to the triggering issue on schedule events), so it still carries the stale cause. Re-triage it.
- Stale closures still failing: #90719 (claim group, closed NOT_PLANNED 2026-12-21), #90720 (pr-triage-agent 0/4, closed NOT_PLANNED 2026-12-21). Re-triage requested.
- Open P1s: #91632 (scooby-doo-dispatcher 2/24), #91631 (security-review 0/1 executed, conclusion step), #91633 (daily setup/gate failures, unverified cause), #88854 (eslint-monster and eslint-refiner 0/9).
- Metric caveat: the collector counts `cancelled` as failed (`metrics-collector.md` line 316). changeset, firewall-escape, refiner, and smoke-gemini show 0% for this reason.
- Unverified: run logs return HTTP 403, so failure causes are inferred from job and step conclusions only.

## Run 2026-12-22 (superseded)

- Run 50972373219 (actor pelikhan). Window 2026-12-21T02:44:21Z–2026-12-22T02:44:21Z (24h). Top-level `collection_status: partial`, but all 383 per-workflow records report coverage complete. Run logs HTTP 403 (DIFC). Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory 383 executable, 383 lock files. Totals: 3,928 runs, 1,754 executed (1,445 successful, 309 failed), 2,085 skipped, 89 action-required.
- Tiers (sum 383): Healthy 59, Warning 7, Critical 26, Low-sample 174, Inactive 94, Command gating (expected) 23. Command/mention workflows with zero activated runs are command gating, not Inactive.
- Trends: 7-day and 30-day rates unavailable. Daily snapshots from 2026-12-09 are partial, with cohort sizes 377 to 402. Not comparable to 12-21.
- Root causes verified: CI `make test-guidance` fails on `ECANCELED`. `work_queue_git_store.cjs` emits it, and #91461 (9f3abb3) added the test without a `debug-playbook.md` row. Reproduced locally (104 tests in `agentic-workflows/tests`, 1 failure). Queued as P1 issue.
- Queued P1 issues: CI red on main (ECANCELED), security-review 0/3 in conclusion, scooby-doo-dispatcher 1/24, systemic daily setup/gate failures (six workflows). Dashboard queued.
- Stale closures: #90719 and #90720 were closed NOT_PLANNED on 2026-12-21 while their workflows still fail. Re-triage requested in the dashboard. Status comments could not be posted: `add_comment` is limited to the triggering target in this workflow.
- #90006 and #90008 remain CLOSED NOT_PLANNED (2026-12-19).
- Unverified: `daily-workflow-security-model` tracker status. Daily setup-failure cause is unverified.

## Run 2026-12-21 (superseded)

- Run 50728497741 (actor pelikhan). Metrics window 2026-12-20T02:42:48Z–2026-12-21T02:42:48Z (coverage 0.61h, `coverage_complete: false`, `collection_status: partial`, API fallback). Run logs HTTP 403. Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 383 executable `.md`, 383 lock files, 0 missing. Metrics has 402 records, all `coverage: partial` (one page of runs each). Tiers not assigned: zero counts mean not observed, not inactive. Trends unavailable (partial daily snapshots, cohort and window differ from 12-20).
- Pre-filtered observed failures (partial, not tier evidence): CI 0/3, Benchmarks 0/2, CGO 1/2, daily-community-attribution 0/1, daily-compiler-threat-spec-optimizer 0/1, smoke-codex 0/1, Smoke Trigger 0/1, Smoke Water 0/1, Smoke Multi Caller 0/1. `scooby-doo-dispatcher` shows 0 runs in this partial snapshot; not treated as recovery.
- NEW P1 (filed this run): CI red on main. 29 of the last 30 CI runs failed, none succeeded since 2026-12-20T20:12Z (1 run in progress). Run 50723594028 failed two jobs: spec-pin validation (tracked by #90930, open) and release-alignment validation (untracked). Filed as a P1 tracker, temporary id #91035.
- Still open: #90719 (claim-group P1), #90720 (pr-triage-agent P1), #88854 (eslint P1). #90006 and #90008 remain CLOSED not_planned (verified 2026-12-21, not reopened).
- Dashboard: "Workflow Health Dashboard - 2026-12-21" created this run.

## Run 2026-12-20 (superseded)

- Run 50580792695 (actor pelikhan). Window: 2026-12-19T02:39:35Z–2026-12-20T02:39:35Z (24h). `collection_status: partial`, github_api_fallback. Run logs unavailable (agenticworkflows logs HTTP 403 / integrity-filtered). Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 383 executable `.md` in `workflow-list.txt` (382 in metrics), 383 lock files, 0 missing. `spec-triangulation` has no metrics entry and is counted as Unavailable. 163 shared `.md` under `.github/workflows/shared/` excluded.
- Totals (measured 382): 2,446 runs, 1,202 executed (924 successful, 278 failed), 1,163 skipped, 81 action_required.
- Tiers (overall 382): Healthy 35, Warning 2, Critical 32, Low-sample 150, Inactive 163, Unavailable 0 (+1 inventory gap). Sum 382.
- Success rates are recomputed as successful / executed. The `success_rate` field is a fraction and is null for 163 inactive workflows; it is not used for tiers.
- Command/mention-triggered (67): none in Critical. Activated runs are scored only; the rest are command gating (expected).
- Critical, non-command (0%): scooby-doo-dispatcher 0/23, code-scanning-fixer-worker 0/18, smoke-work-queue-worker 0/17, daily-go-test-parallelizer 0/11, eslint-monster 0/6, pr-triage-agent 0/4, smoke-work-queue-monitor 0/4, eslint-miner 0/2. Critical total 32 (all at or below 50%); 19 of them at about 33%, 8 with zero successes and executed ≥2.
- Live failing steps (latest runs): scooby-doo-dispatcher `agent :: Prepare scooby-snack issue work`, `safe_outputs :: Process trusted work queue controls`; smoke-work-queue-worker `agent :: Assert smoke Claim completion intent`, `verify_smoke_completion`; code-scanning-fixer-worker `safe_outputs :: Post Build gh-aw CLI` (12-19 note listed the claim step; this run's latest failure is at Post Build); daily-go-test-parallelizer `conclusion :: Handle agent failure`; pr-triage-agent `agent :: Execute GitHub Copilot CLI`.
- Trackers: #90006 (claim group P1) and #90008 (DGTP P1) were CLOSED NOT_PLANNED 2026-12-19T06:40Z, while their workflows still fail on 2026-12-20. Reopen or re-decide. Filed: claim-group P1 (new, replaces closed #90006 basis) and pr-triage-agent P1 (new, untracked). #88854 (eslint P1) still OPEN; eslint-monster 0/6 and eslint-refiner 5/6 are now different from the 0/3 basis in its body.
- auditor 11/23 (48%) is a 24h average. Recent scheduled runs succeeded, so it is not reported as a current failure.
- Non-comparable to 2026-12-19 (cohort 381 vs 382; window differs; tier method corrected). 7/30-day trends unavailable: daily snapshots are partial and mixed-source. The 12-19 dashboard's tier counts used a different success-rate basis and should not be compared directly.
- Root causes unverified (logs 403). #90294 (claim.context ENOENT, gh-aw binary not mounted) is a candidate hypothesis for the claim-step failures, not confirmed.
- Dashboard: "Workflow Health Dashboard - 2026-12-20" created this run.

