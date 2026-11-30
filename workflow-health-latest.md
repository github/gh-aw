# Workflow Health Manager — 2026-11-30 (metrics snapshot 2026-11-30T03:18Z)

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
