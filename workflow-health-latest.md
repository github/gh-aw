# Workflow Health Manager — 2026-12-06 (metrics snapshot 2026-12-06T03:03Z)

- Window: 2026-12-05T02:37Z–2026-12-06T02:37Z. `collection_status: partial`. Logs HTTP 403 (DIFC). Compile status unavailable (install-only).
- Inventory: 375 executable, 375 locks, 0 missing. Metrics 375 entries.
- Non-command cohort 306: Critical 5, Warning 1, Healthy 20, Low-sample 148, Inactive 132. Sum 306. Recomputed from `metrics/latest.json`.
- Command/mention 69 (activated-run scoring): Critical 1 (smoke-copilot 0/2, covered by open Smoke Copilot trackers), Healthy 8, Low-sample 37, Inactive 23 (command gating for 5 with no activated runs). Sum 69.
- Non-comparable to 2026-12-05 (window and cohort differ). Daily snapshots 12-03 and 12-04 missing, so 7/30-day trends are unavailable.
- Critical non-command, with tracker status:
  - eslint-monster 0/6 and eslint-refiner 0/6. Still fail on workflow_dispatch at 12-05 10:58–10:59Z (runs 47512091362, 47512085025). #83896 closed NOT_PLANNED 12-05 14:40Z, so the stale attribution is removed. Only open tracker: #84346 (agent-performance). Comment via add_comment rejected (schedule trigger). Evidence folded into the 12-06 dashboard.
  - daily-safeoutputs-git-simulator 0/2 snapshot. Covered by #84903 (open).
  - visual-regression-checker 1/7. Covered by open #84840, #84823, #84843, #84814.
  - auto-triage-issues 2/7. Covered by #83741 (open).
- Warning: ai-moderator 56/72. P1 #84560 (open).
- Self-workflow (workflow-health-manager) failed 12-04 and 12-05 scheduled runs. Covered by group #84561 (open).
- Dashboard: "Workflow Health Dashboard - 2026-12-06" published this run. Supersedes 2026-12-05 (#84563).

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

## Prior run (2026-11-29T03:02Z), superseded

- Snapshot: 2026-11-28T03:08Z; window 2026-11-27T02:52Z–2026-11-28T02:52Z. Collection partial: run counts from GitHub API fallback; logs, safe outputs, cost and tokens unavailable.
- Copilot Session Insights: 8 consecutive scheduled failures Nov 20–27 (last 06:45Z, SHA ca7ccb770f). Tracker #81538 closed. Fix PR #81699 merged 2026-11-27T17:25Z, after the last failing run. Fix unverified until the next scheduled run. No new P1 filed; comment on dashboard #81539.
- Architecture Guardian (#81536): latest run succeeded 11-27 14:14Z after 5 failures. Keep open until another green window.
- Daily Documentation Diagram (#81537): latest run succeeded 11-27 04:54Z after 7 failures. Keep open.
- smoke-work-queue-dispatcher (#81440): 3 consecutive successes since 11-27 12:31Z. Keep open.
- Expiry: `[aw]` failure trackers (e.g. #81495) auto-close NOT_PLANNED at 24h expiry. This is not a fix; maintainer decision pending.
- Stale attributions removed: #81205, #81181, #81201, #80956, #79686 are closed; do not cite as open fixes.
- Labels `priority-p1` and `type-failure` exist (earlier note was wrong).

## Prior run (2026-11-27T04:31Z), superseded
- Snapshot: 2026-11-27T02:53:28Z; 24h window 2026-11-26T02:50:11Z–2026-11-27T02:50:11Z. Collection partial: run counts use full-window paginated Actions API fallback; logs, safe outputs, engagement, cost and tokens are incomplete or unavailable.
- Inventory: 371 executable workflows, 371 corresponding locks, no missing locks. `compile-validate.txt` only reports installation; compilation success and warnings are unavailable, not inferred from locks.
- Measured non-command workflows: 304. Healthy 15, Warning 3, Critical 2, Low-sample 160, Inactive 124 (sum 304). Command/mention workflows: 67 unavailable for activated-run scoring; raw runs include expected command gating and do not identify activated runs. Prior dashboard is non-comparable because the measured cohort differs.
- Critical: auto-triage-issues 4/8 successful, tracker #81455; smoke-work-queue-dispatcher 2/4, tracker #81440. Warning: auditor 17/24 (#81203), daily-go-test-parallelizer 8/12, visual-regression-checker 3/4. These are execution-rate tiers, not root-cause diagnoses.
- Repeated failures despite low snapshot samples: Copilot Session Insights 7/7 scheduled failures Nov 20–26, activation `Check workflow lock file`; Daily Documentation Diagram 7/7 Nov 20–26, conclusion `Handle agent failure`; Architecture Guardian 5/5 weekday runs Nov 20 and 23–26, engine step failures. Three separate P1 issue creation requests accepted this run; actual issue numbers assigned on publication.
- Other repeated failures are tracked: security audit 8/8 Nov 20–27 (#81495); model inventory 6/7 Nov 20–26 (#81470); workflow audit 7/7 (#81459); issue clustering 7/7, prior different failed job #81001; BYOK Ollama 5/5 (#81463); cache analyzer 7/7 (#81436); ecosystem explorer 7/7 (#81395); formal verifier 7/7 (#81401). Failure boundaries do not prove common cause.
- code-scanning-dispatcher: 6/6 in snapshot, seven successes since 2026-11-26T04:16Z; previous tracker #80956 closed NOT_PLANNED. Do not retain old failure attribution. #81205 and #81181 are closed; current trackers above. #81201 closed, #81203 and cascade tracker #80251 open. #79686 is closed; ongoing parallelizer failures are not evidence its fix remains pending.
- 7-day and 30-day trends unavailable: Nov 21 and 24 daily snapshots missing; Nov 10 also missing for 30-day window, and several snapshots partial. MTBF unavailable without complete timestamped failure history. Failed-log access HTTP 403; error types and shared causation remain unverified. Safe-output quota, API usage and weekly runtime unavailable.
- Labels `priority-p1` and `type-failure` were not found in the enumerated labels; new issues use `workflow-health` and state priority in body. No repo source changes.
