# Workflow Health Manager — 2026-12-19 (metrics snapshot 2026-12-19T02:42Z)

- Run 50443307105 (actor pelikhan). Window: 2026-12-18T02:37Z–2026-12-19T02:37Z (24h). `collection_status: partial`, github_api_fallback. Logs HTTP 403 (DIFC). Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 382 executable, 382 lock files, 0 missing; 111 shared `.md` excluded. Metrics 381 entries; Unavailable 1 (`split-agentic-workflow-health`). Totals: 1,780 runs, 1,095 executed (824 successful, 271 failed), 614 skipped, 71 action_required.
- Tiers (overall 382): Healthy 25, Warning 1, Critical 45, Low-sample 128, Inactive 182, Unavailable 1. Sum 382. Command/mention 67 (activated runs only): Healthy 7, Low-sample 6, Inactive 54. Non-command 315: Healthy 18, Warning 1, Critical 45, Low-sample 122, Inactive 128, Unavailable 1.
- Command classification uses only the `slash_command`/`command`/`mention` keys under `on:`. `command:` under `mcp.servers` (for example jsweep, eslint-miner) is not a trigger. jsweep is non-command, 1/3, Critical.
- Non-command Critical (0%): code-scanning-fixer-worker 0/18, daily-go-test-parallelizer 0/11, eslint-monster 0/3, eslint-refiner 0/3, scooby-doo-dispatcher 0/24, smoke-work-queue-monitor 0/4, smoke-work-queue-worker 0/29. Plus 33% (1/3) group of about 30 workflows and 50% group (incl. spec-extractor, typist).
- Failing steps (live, run-level): scooby-doo-dispatcher `agent :: Prepare scooby-snack issue work` and `safe_outputs :: Process trusted work queue controls`; smoke-work-queue-worker `agent :: Assert smoke Claim completion intent` and `verify_smoke_completion`; eslint-monster `agent :: Run ESLint factory pre-check`; eslint-refiner `safe_outputs :: Finish work queue claim`; daily-go-test-parallelizer `conclusion :: Handle agent failure` (latest completed 50431819231). `safe_outputs :: Finish work queue claim` also fails in daily-spending-forecast, daily-tlc-test-expert, workflow-normalizer, typist. `agent :: Start MCP Gateway` fails in daily-spending-forecast, workflow-normalizer. `Post Build gh-aw CLI` fails in issue-triage-agent (activation) and daily-tlc-test-expert.
- Trackers this run: dashboard "Workflow Health Dashboard - 2026-12-19" created. No new P0/P1 issues filed; existing #90006 (claim group) and #90008 (DGTP) cover the main groups. `update_issue` on scheduled runs requires a triggering issue, and `add_comment` is status-only, so stale figures in #90006, #90008, and #88854 could not be corrected. Those corrections are in the dashboard.
- Non-comparable to 2026-12-18 (window and cohort differ). 7/30-day trends unavailable (daily snapshots partial).
- Root causes unverified (logs HTTP 403). #90294 and #90266 are candidate hypotheses for the claim and MCP gateway steps, not confirmed.

## Prior run (2026-12-18, metrics snapshot 2026-12-18T02:43Z), superseded

- Run 50224794112 (actor pelikhan). Window: 2026-12-17T02:43Z–2026-12-18T02:43Z (24h). `collection_status: partial`, github_api_fallback. Logs HTTP 403 (DIFC). Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 381 executable, 381 lock files, 0 missing. Metrics 381 entries. Measured 381. Totals: 2,990 runs, 1,471 executed (1,161 successful, 310 failed), 1,449 skipped, 70 action_required.
- Tiers: Healthy 35, Warning 1, Critical 58, Low-sample 159, Inactive 128. Sum 381. Non-command 313: Healthy 26, Warning 1, Critical 45, Low-sample 134, Inactive 107. Command/mention 68 (activated runs only): Inactive 21, Healthy 9, Critical 13, Low-sample 25. Command Critical are "command gating (expected)" only where activated runs are short-lived; treat as provisional.
- 7/30-day trends unavailable: daily snapshots are mostly partial and mixed-source. The 2026-12-18 snapshot is the only full-window one in its series. Not comparable to 2026-12-16 (window and cohort differ). Do not describe changes as regression or recovery.
- Critical, non-command, notable: `code-scanning-fixer-worker` 0/18; `scooby-doo-worker` 0/12; `smoke-work-queue-worker` 0/12; `smoke-work-queue-monitor` 0/4; `scooby-doo-dispatcher` 5/23 (alternating scheduled runs); `daily-go-test-parallelizer` 2/11 (no open tracker; #89649 and #89580 CLOSED). About 40 daily workflows fail at `safe_outputs :: Finish work queue claim` on `workflow_dispatch`, with scheduled runs often succeeding.
- eslint-monster, eslint-refiner, eslint-miner: 0 executed in this window. Last runs were workflow_dispatch failures 2026-12-15. The old 0/9 basis is stale.
- Healthy above threshold in this window: ponytail-reviewer 52/59 (88%), test-quality-sentinel 56/67 (84%). code-scanning-dispatcher 6/6.
- Live-state corrections (verified 2026-12-18): #88854 (eslint P1) is OPEN (updated 2026-12-15), not CLOSED as shared-alerts said. #88856 (scooby P1) and #88857 (dispatch group) are CLOSED not_planned. #88858 and #89258 (dashboards) are CLOSED. #89257 is CLOSED.
- Writes this run: P1 issue for the shared `Finish work queue claim` group; P1 issue for daily-go-test-parallelizer; dashboard "Workflow Health Dashboard - 2026-12-18". `add_comment` is restricted to the `status` target, so #88854 could not be commented on; the correction is recorded in the dashboard instead.
- Root causes unverified (logs 403). The shared step name is confirmed, not its error code.
- Open WH trackers at close of run: new claim-group P1, new DGTP P1, dashboard 2026-12-18, and #88854 (stale basis).

## Prior run (2026-12-16, metrics snapshot 2026-12-16T02:46Z), superseded

- Run 49718515822 (actor pelikhan). Window: 2026-12-15T02:38Z–2026-12-16T02:38Z. `collection_status: partial`, github_api_fallback. Logs HTTP 403 (DIFC). Paginated run-list queries also returned 403, so work-queue counts come from the metrics snapshot and an earlier in-run listing, not a re-query. Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 381 executable, 381 lock files, 0 missing. Metrics 381 entries. Measured 381.
- Tiers: Healthy 48, Warning 11, Critical 40, Low-sample 160, Inactive 122. Sum 381. Non-command 313: Healthy 41, Warning 10, Critical 15, Low-sample 146, Inactive 101. Command/mention 68: Healthy 7, Warning 1, Critical 25, Low-sample 14, Inactive 21. The 25 command Critical are provisional: metrics count cancelled/skipped PR runs as failed, so they are likely gating artifacts pending an activated-run recount.
- Non-comparable to 2026-12-15 (window, cohort, and command classification differ). 7/30-day trends unavailable (daily snapshots partial).
- Non-command Critical: scooby-doo-dispatcher 1/24 (41 consecutive scheduled failures; latest [49711824728](https://github.com/github/gh-aw/actions/runs/49711824728), 2026-12-16T03:39Z; last success 2026-12-14T10:42Z; failing job `activation`, step `Snapshot work queue state`). eslint-monster 0/9. eslint-refiner 4/9 (recovering from 0/9). daily-action-setup-security-audit 0/2 (scheduled `Submit scheduled work`, latest 49701409284). daily-regression-audit-kiro 1/2 (scheduled `Submit scheduled work`, latest 49700179811). daily-credit-limit-test 1/2 (#89207 open). daily-security-observability, daily-workflow-security-model, issue-triage-agent, spec-extractor, squad-game-planner 1/3 each. smoke-work-queue-monitor 2/4. changeset 0/5, refiner 0/5, firewall-escape 0/4: mostly skipped or cancelled PR runs, not execution failures.
- Scheduled dispatcher pattern: "Work Queue Dispatcher (daily)" showed about 33 scheduled failures in-run (failing job `Dispatch work queue pool daily`). Unverified; re-query blocked by 403.
- Writes this run: created new P1 tracker for scheduled `Submit scheduled work` failures (daily-action-setup-security-audit, daily-regression-audit-kiro) and dashboard "Workflow Health Dashboard - 2026-12-16". No existing issue was updated or closed (safe-output update not used; schedule runs have no target). Stale counts remain: #88856 still says 12 scheduled failures (actual 41); #88854 still says eslint-refiner 0/9 (actual 4/9). Dashboard #88858 (2026-12-15) remains open and should be closed by a human or a run with an explicit target.
- Still open: #88855 group, #88857 eight dispatch-failure workflows.
- Root causes unverified (logs 403).

## Prior run (2026-12-15, superseded)

- Window: 2026-12-14T02:45:38Z–2026-12-15T02:45:38Z. `collection_status: partial`, `github_api_fallback`. Logs HTTP 403 (DIFC). Safe-output, token, cost, quality metrics unavailable (not zero). Compile status unavailable (`compile-validate.txt` is install-only).
- Inventory: 381 executable, 381 lock files, 0 missing. Metrics 381 entries. Measured 381.
- Tiers (non-command 313): Healthy 54, Warning 3 (code-contracts 5/8, daily-declarative-engine-improver 2/3, prompt-clustering-analysis 2/3), Critical 13, Low-sample 130, Inactive 113. Command/mention 68 (activated-run scoring): Healthy 8, Low-sample 5, command gating (expected) 55. Overview: Healthy 62, Warning 3, Critical 13, Low-sample 135, Inactive 113, command gating 55, Unavailable 0. Sum 381.
- Non-comparable to 2026-12-12 (window and cohort differ). 7/30-day trends unavailable (daily snapshots partial).
- Critical: scooby-doo-dispatcher 1/24; eslint-monster 0/9; eslint-refiner 0/9; code-architecture 3/8 (recovering: 4 straight successes since 2026-12-14T18:45Z); daily-graft-intelligence, daily-security-observability, daily-workflow-security-model, eslint-miner, issue-triage-agent, jsweep, spec-extractor, squad-game-planner, workflow-normalizer 1/3 each. jsweep failures were 2026-12-14 only; latest 4 runs succeeded.
- Trackers filed this run: scooby P1 (replaces #87526), eslint pair P1 (replaces #87525), grouped P1 for eight dispatch-failure workflows incl. eslint-miner and spec-extractor (replaces #87527). Dashboard 2026-12-15 filed.
- Prior 2026-12-12 trackers #87525, #87526, #87527 and dashboard #87528 closed 2026-12-13T06:50Z. Do not cite them as open.
- Scooby: 12 of 12 latest scheduled runs failed (latest [49457585938](https://github.com/github/gh-aw/actions/runs/49457585938), 2026-12-15T03:45Z). Root cause unverified.
- Dispatch-failure group: scheduled runs succeed while workflow_dispatch fails on 2026-12-14 (issue-triage-agent, daily-graft-intelligence, squad-game-planner, workflow-normalizer, daily-security-observability, daily-workflow-security-model, spec-extractor, eslint-miner). Failing steps differ. No shared cause established.
- Root causes are unverified (logs HTTP 403, DIFC).

## Prior run (2026-12-12, metrics snapshot 2026-12-12T02:49Z), superseded

- Window: 2026-12-11T02:43Z–2026-12-12T02:43Z (19.16h). `collection_status: partial`, `github_api_fallback`. Logs HTTP 403 (DIFC). Safe-output, token, cost metrics unavailable (not zero).
- Inventory: 378 executable, metrics 378 entries. Non-comparable to 2026-12-11 (window and cohort differ). 7/30-day trends unavailable (daily snapshots partial).
- Tiers (non-command 308): Healthy 35, Warning 3 (daily-declarative-engine-improver 2/3, pr-triage-agent 2/3, auditor 13/19), Critical 9, Low-sample 94, Inactive 167. Command/mention 70: Healthy 9, Low-sample 27, command gating (expected) 34. Overview: Healthy 44, Warning 3, Critical 9, Low-sample 121, Inactive 167, command gating 34. Sum 378.
- Critical: scooby-doo-dispatcher 1/19; eslint-monster 0/9; eslint-refiner 0/9; daily-graft-intelligence 1/3; daily-security-observability 1/3; issue-triage-agent 1/3; squad-game-planner 1/3; prompt-clustering-analysis 1/2; daily-credit-limit-test 1/2 (tracked by #87449).
- Trackers filed this run: scooby P1 (supersedes #87048), eslint pair P1 (supersedes #87050), grouped P1 for six untracked dispatch-failure workflows. Dashboard 2026-12-12 filed. Auditor is Warning (13/19), so #87051 is not re-filed.
- Scooby: 10+ consecutive hourly scheduled failures 2026-12-11T18:43Z–2026-12-12T03:44Z (latest completed failure 48926828722). Run 48932333311 started 04:43Z. Root cause unverified.
- Eslint pair: failing on workflow_dispatch; latest inspected 48749433212 (step Run ESLint factory pre-check). Root cause unverified.
- Six dispatch-failure workflows: failing steps differ by workflow (Execute Pi CLI; Collect recent repository activity; Save agent config folders for base branch restoration; Process Safe Outputs). No shared cause established.
- Dashboard 2026-12-12 supersedes the 2026-12-11 dashboard #87052.

## Prior run (2026-12-11, metrics snapshot 2026-12-11T02:49Z), superseded

- Window: 2026-12-10T02:48Z–2026-12-11T02:48Z. `collection_status: partial`, `github_api_fallback`. Logs HTTP 403 (DIFC). Safe-output, token, cost metrics unavailable (not zero). Compile status unavailable (install-only).
- Inventory: 377 executable, 377 locks, 0 missing. Metrics 377 entries, none extra.
- Tiers (non-command 309): Healthy 49, Warning 2 (auditor 17/24, jsweep), Critical 15, Low-sample 129, Inactive 114. Command/mention 68 (activated-run scoring): Healthy 5, Warning 4, Low-sample 6, command gating (expected) 53. Dashboard overview: Healthy 54, Warning 6, Critical 15, Low-sample 135, Inactive 114, command gating 53.
- Non-comparable to 2026-12-10 (window differs). Daily snapshots partial. 7/30-day trends unavailable.
- Corrections: Auditor is 17/24 (71%, Warning), not 0/24; the old P1 basis was stale. eslint-monster and eslint-refiner are 0/6 each, not 0/9.
- P1 trackers #86623 (scooby), #86624 (eslint pair), #86625 (Auditor) expire at about 2026-12-11T04:47Z. `update_issue` is rejected on schedule runs, so they were re-filed as new issues via `create_issue` (safeoutputs `so_bRuKJiK_TCqr`, `so_TXI9gEiCTUmS`, `so_qaajqgNzQGaj`). Treat the old numbers as superseded once they expire. Note: the re-filed bodies say "expired at 04:47Z"; the wording is premature.
- Scooby latest scheduled failure: [48708190567](https://github.com/github/gh-aw/actions/runs/48708190567) (agent: Prepare scooby-snack issue work; safe_outputs: Process trusted work queue controls). Root cause unverified.
- Dashboard: "Workflow Health Dashboard - 2026-12-11" via `create_issue`. Supersedes 2026-12-10 dashboard #86626.

## Prior run (2026-12-10, metrics snapshot 2026-12-10T02:57Z), superseded

- Window: 2026-12-09T02:48Z–2026-12-10T02:48Z. Tiers (non-command 309): Healthy 47, Warning 1, Critical 17, Low-sample 137, Inactive 107. Command/mention 68: Healthy 8, Low-sample 36, command gating 24.
- Trackers filed then: #86623, #86624, #86625 (now expired, see 12-11). Dashboard #86626. Firewall-escape: 18 open duplicates (P2 consolidation). VRC trackers #85797 and #85775 closed.

## Prior run (2026-12-09, metrics snapshot 2026-12-09T02:48Z), superseded

- Window: 2026-12-08T02:42Z–2026-12-09T02:42Z. `collection_status: partial`, `github_api_fallback`. Logs HTTP 403 (DIFC). Safe-output, token, cost metrics unavailable (not zero). Compile status unavailable (install-only).
- Inventory: 377 executable, 377 locks, 0 missing. Metrics 377 entries, none extra.
- Non-command cohort 309: Critical 18, Warning 4, Healthy 47, Low-sample 117, Inactive 123. Sum 309.
- Command/mention 68 (activated-run scoring): Critical 25, Warning 3, Healthy 5, Low-sample 3 (sum 36). Command gating (expected, executed = 0): 32.
- Metrics count `cancelled` pull_request runs as failed (e.g., smoke-kiro: 17 counted failed, most pull_request runs cancelled while scheduled runs succeed). Command Critical tier is provisional until classification is verified. Cause of cancellations unverified.
- Non-comparable to 2026-12-08 (window and cohort differ). Daily snapshots 12-03 and 12-04 missing; all others partial. 7/30-day trends unavailable.
- Material delta: scooby-doo-dispatcher (#85809, P1) still failing. 8 consecutive hourly failures since 2026-12-08T20:39Z, latest run 48223331001 (2026-12-09T03:45Z). The "12 consecutive" count in #85809 is stale. The correction was NOT applied: `update_issue` is rejected on schedule runs without an explicit target, so #85809 still says 12.
- Auditor: failing schedule runs since 2026-12-08T21:27Z (latest 48229597162, completed failure 2026-12-09T04:35Z). Failing step `Collect health failures, cached logs and bounded audits` (the job-level failure is `Collect failure evidence`). Root cause unverified. Open "[aw] Failed jobs: Auditor" issues: 74 (58 on 12-08). Consolidation needed.
- Firewall-escape: 4 open "[Firewall Test] Escape test failed" duplicates (#85806, #85373, #84906, #84565). Consolidation needed.
- Dashboard for this run: created as "Workflow Health Dashboard - 2026-12-09" (safeoutputs `so_NU8xpxLLSceX`). Prior #85811 was NOT closed (`update_issue` rejected on schedule runs), so it remains open and is superseded by the new dashboard.
- Stale attributions checked: #85571 (eslint) open; #85797 and #85775 (VRC) closed; #82710 (auditor) closed. None removed this run.

## Prior run (2026-12-08, metrics snapshot 2026-12-08T02:46Z), superseded

- Window: 2026-12-07T02:46Z–2026-12-08T02:46Z. `collection_status: partial`, `github_api_fallback`. Logs HTTP 403 (DIFC). Safe-output, token, and cost metrics unavailable (not zero). Compile status unavailable (install-only).
- Inventory: 376 executable, 376 locks, 0 missing. Metrics 376 entries, none extra.
- Non-command cohort 309: Critical 17, Warning 7, Healthy 50, Low-sample 145, Inactive 90. Sum 309.
- Command/mention 67 (activated-run scoring): Critical 8, Healthy 11, Low-sample 28, Inactive 20. Sum 67.
- Non-comparable to 2026-12-06 (window and cohort differ). Daily snapshots 12-03 and 12-04 missing, so 7/30-day trends are unavailable.
- New untracked P1: scooby-doo-dispatcher (hourly schedule) 17 consecutive failures 2026-12-07T12:42Z to 2026-12-08T04:39Z. Failed jobs `agent :: Prepare scooby-snack issue work` and `safe_outputs :: Process trusted work queue controls`. Latest run [47988266849](https://github.com/github/gh-aw/actions/runs/47988266849).
- Stale trackers replaced: #84346 closed → current eslint tracker #85571. VRC trackers #84814, #84823, #84840, #84843 closed → open #85797, #85775. Auditor #82710 closed 12-08 03:33Z; 58 open "[aw] Failed jobs: Auditor" duplicates (`--limit 500`).
- Prior dashboards: 12-06 (#84905, closed 12-07), 12-05 (#84563, closed 12-06). Superseded by the 12-08 dashboard.

## Prior run (2026-12-05, metrics snapshot 2026-12-05T03:01Z), superseded


- Window: 2026-12-04T02:37Z–2026-12-05T02:37Z. `collection_status: partial` (22.7 of 24 h). Run counts from GitHub API fallback; logs (HTTP 403 DIFC), safe outputs, tokens, cost unavailable.
- Inventory: 375 executable, 375 locks, 0 missing. Metrics 375 entries, none extra. Compile status unavailable (`compile-validate.txt` is install-only).
- Non-command cohort 306: Critical 7, Warning 1, Healthy 16, Low-sample 118, Inactive 164. Sum 306.
- Command/mention 69 (activated-run scoring): Critical 1, Healthy 7, Low-sample 16, command gating (no activated runs) 45. Sum 69.
- Non-comparable to 2026-12-02 (different window and cohort).
- Critical, untracked: ai-moderator 17/29 snapshot (68 skipped, not counted). Live since 12-04 02:37Z (window start): 17 pull_request failures, earliest [47254239965](https://github.com/github/gh-aw/actions/runs/47254239965) at 12-04 02:47Z, latest [47457156174](https://github.com/github/gh-aw/actions/runs/47457156174) at 12-05 00:49Z. Failing step unverified (jobs API returned no step detail; logs 403). P1 issue filed this run.
- Critical, untracked: smoke-claude-dynamic 1/2 snapshot. 4 push-run failures on main since 12-02 (latest verified 12-04 04:53Z, run 47269877528, failing step "Verify packaged Claude dynamic workflow evidence"); last run 12-04 16:53Z succeeded. P1 issue filed this run.
- Critical, tracked: contribution-check 2/5 (#83577, #84487); daily-credit-limit-test 1/2 (#84488); eslint-monster 0/3 (#83896); eslint-refiner 0/3 (#84346); visual-regression-checker 0/3 (#84478). Command Critical: smoke-codex 0/2 (#84507, #84261).
- Warning: auto-triage-issues 9/13 snapshot (#83741, #84389).
- Closed; do not cite as open: #82995, #83028, #83128, #83135, #83245, #83255, #83257, #83261, #83151, #83181, #81203. Prior dashboard #82752 and parent #82753 closed.
- Trends: 7-day and 30-day unavailable (daily snapshots partial).
- Dashboard: "Workflow Health Dashboard - 2026-12-05" published this run via `create_issue`. Supersedes the 12-02 dashboard.

## Prior run (2026-12-02, metrics snapshot 2026-12-02T03:02:06Z), superseded

- Window: 2026-12-01T03:02Z–2026-12-02T03:02Z. `collection_status: partial` (4.7 of 24 h covered). Run counts from GitHub API fallback; logs (HTTP 403 DIFC), safe outputs, tokens, cost unavailable.
- Inventory: 372 executable, 372 locks, 0 missing. Compile status unavailable (`compile-validate.txt` is install-only). Metrics holds 399 entries vs 372 inventory; entries outside the inventory (e.g. cgo, ci, dynamic/dependabot/dependabot-updates) are unscored.
- Non-command cohort 303: Healthy 11, Warning 1, Critical 3, Low-sample 26, Inactive 262 (zero observed runs under partial coverage; not established inactive). Sum 303.
- Command/mention 69 (activated-run scoring): Healthy 14, Critical 2, Low-sample 8, command gating (no activated runs) 45. Sum 69.
- Non-comparable to 2026-12-01 (different window and cohort).
- Critical: auditor 1/4 snapshot. Live scheduled failures 12-01 23:30Z, 12-02 00:59Z, 01:40Z, 02:39Z; success 03:38Z. Failing step "Collect health failures, cached logs and bounded audits". Tracker #82710 commented 12-02. #81203 (open since 11-26) overlaps. changeset 0/2 snapshot. Live pull_request failures 12-02 00:23Z, 01:15Z, 04:16Z, 04:31Z. Tracker #83128 open. daily-go-test-parallelizer 1/3 snapshot. HTTP 429 trackers #82995, #83028, #83151, #83181 open; Codex CLI agent step failures.
- Command/mention Critical: smoke-codex 0/2 snapshot. Live failures 12-02 04:14Z and 04:16Z at detection step. Five open trackers (#83135, #83245, #83255, #83257, #83261) are duplicates. smoke-gemini 0/2 snapshot. Live "Execute Gemini CLI" failure 04:16Z. Tracker #82975 open.
- Warning: visual-regression-checker 4/6 snapshot. Latest live run succeeded 02:16Z. #82671 closed 12-01 14:43Z. #83013 and #83034 open.
- Closed; do not cite as open: #82697, #82671, #82595, #82554, #82274, #82325, #82337, #82082, #82377, #82752 (prior dashboard). smoke-work-queue-worker 3/3 and code-scanning-dispatcher 1/1 in snapshot.
- Trends: 7-day and 30-day unavailable (all daily snapshots partial).
- Dashboard: "Workflow Health Dashboard - 2026-12-02" via `create_issue`. Supersedes #82752. Parent group #82753 open.

### Prior run (2026-12-01T03:05Z), superseded

- Window: 2026-11-30T03:05:25Z–2026-12-01T03:05:25Z. `collection_status: partial`; logs, safe outputs, cost, tokens and engagement unavailable.
- Inventory: 372 executable workflows, 372 locks (no missing). 69 command/mention workflows excluded from tiers ("command gating (expected)"). Compile status unavailable (`compile-validate.txt` reports installation only). `daily-go-osv-scan` absent from snapshot (unavailable, not inactive).
- Measured non-command cohort: 302. Healthy 3, Warning 2, Critical 3, Low-sample 24, Inactive 270 (sum 302). Non-comparable to 2026-11-30 (different window and cohort).
- Critical: smoke-work-queue-worker 0/3 (live: 3 consecutive workflow_dispatch failures to 12-01 01:05Z; tracker #82697 open). visual-regression-checker 0/2 (live pull_request failures 00:53Z and 01:25Z; tracker #82671 open). ai-moderator 1/4 (snapshot). Live 100-run sample (11-30 21:46Z–12-01 04:36Z): 25 success, 5 failure, 70 skipped; failures on pull_request events; failed job names unavailable; no tracker. Snapshot and live disagree; re-check next run.
- Warning: auditor 3/5 (live 10 failure, 16 success since 11-30 03:05Z; trackers #81203 and #82710 overlap). auto-triage-issues 7/10 (live 6 failure, 32 success; trackers #82595, #82554).
- Healthy: code-scanning-fixer-worker 2/2, daily-go-test-parallelizer 2/2, issue-monster 16/16.
- code-scanning-dispatcher: tracker #82082 closed 11-30 04:48Z; live 7 successes since window start.
- Trends: 7-day and 30-day unavailable (daily snapshots 11-25 to 12-01 partial).
- Dashboard: published via `create_issue` (so_mB4am0vcQhCN), "Workflow Health Dashboard - 2026-12-01". Supersedes #82377.
- API limits: GitHub API rate limited during collection. `gh run list --limit` above 100 returned HTTP 403.

## Prior run (2026-11-30T03:18Z), superseded

- Snapshot 2026-11-30T03:18Z; window 2026-11-29T03:18Z–2026-11-30T03:18Z. Measured 302: Healthy 11, Warning 2, Critical 2, Low-sample 95, Inactive 192.
- ai-moderator 2/14 was treated as a snapshot artifact on 11-30. Withdrawn 12-01: live shows 5 pull_request failures since 11-30 21:46Z.
- Detail from the 11-30 run:
- Window: 2026-11-29T03:18Z–2026-11-30T03:18Z. `collection_status: partial`; run counts from GitHub API fallback; logs, safe outputs, cost and tokens unavailable.
- Inventory: 371 executable workflows, 371 locks (no missing). 69 command/mention-triggered (labelled "command gating (expected)", excluded from tiers). Compile status unavailable (`compile-validate.txt` only reports installation).
- Measured non-command cohort: 302. Healthy 11, Warning 2, Critical 2, Low-sample 95, Inactive 192 (sum 302). Non-comparable to the 2026-11-29 cohort (302 with different tiers, no matched window).
- code-scanning-dispatcher: recovering. Live runs: 4 consecutive successes since 2026-11-29 16:13Z (last failure 12:17Z, HEAD 108691902). Snapshot 4/5 (Healthy). Tracker #82082 stays open pending a full green window. Root cause unverified (logs HTTP 403, DIFC).
- ai-moderator: snapshot 2/14 (Critical) conflicts with live (last 30 runs have no failures; most are event-gated skips). Treated as a partial-snapshot artifact. No P1 filed. Re-check next run.
- auto-triage-issues: snapshot Critical 5/10; tracked by #82274 and #82325.
- avenger: snapshot Warning 2/3; live about 23/24. Snapshot looks stale. Tracked by #82307.
- daily-credit-limit-test: snapshot Critical 1/1; tracked by #82337 (#82029 closed).
- daily-go-test-parallelizer trackers #82039, #82024 and #82078 are closed. Last live run succeeded.
- Trends: 7-day and 30-day rates unavailable. Daily snapshots missing for Nov 10, 21 and 24; most others partial.
- Dashboard: material delta (recovery, snapshot artifact). `add_comment` on tracker #82082 was rejected (scheduled event has no triggering target). Published as new dashboard via `create_issue` (so_M5Jle1mJRc-r). Supersedes #82083.
- Labels `priority-p0`, `priority-p1`, `type-failure`, `type-maintenance`, `workflow-health` are present.
