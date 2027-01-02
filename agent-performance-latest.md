# Agent Performance Analyzer - Latest Run (2027-01-02)

## 2027-01-02 run (discussion posted; 1 issue filed: breaking-change-checker; Saturday)
- Basis: 7-day execution success (quality null). Pooled 12-27 to 01-02: 5,783 executed, 3,787 succeeded (65.5%).
- Bottom 10: eslint-monster 0/54, eslint-refiner 0/54, pr-triage-agent 0/24, firewall-escape 0/23, changeset 0/21, refiner 0/19, daily-compiler-threat-spec-optimizer 0/7, actions-aw-lint-rule-minter 0/6, actions-aw-linter-factory 0/6, code-simplifier 0/6.
- Trackers (verified open): eslint #88854, pr-triage-agent #95522, code-simplifier #95553, prompt quality #95400, collector defect #95399, architecture-guardian #95057.
- Breaking Change Checker: 0 successes in the window. Trackers #91798, #93164, #94748, #95080 were all closed not_planned by expiry (not fixes). New issue filed.
- Expiry-closed trackers (not fixes, do not cite as open): #94375, #95200, #93159, #90203, #93263, #95374, #95269, #93737, #92435.
- Reviewers: Matt Pocock KEEP (7-day 41/41). Design Decision Gate KEEP and monitor (7-day 72%). Impeccable insufficient evidence (path-gated, 0 executed).
- pr-sous-chef 12-24 to 12-31 ran 4-11 successes per day of 116-134 runs. 01-02 is 0/3 (partial).
- Next run: confirm the breaking-change-checker issue has an owner. Re-check #95522 and #95553.

## 2027-01-01 run (discussion posted; 2 issues filed: collector defect, prompt quality; Friday)
- Basis: 7-day execution success (quality null). Production ranking: exec >= 3, excludes smoke-*, squad, q. Bottom 10: eslint-monster 0/63, eslint-refiner 0/63, pr-triage-agent 0/28, firewall-escape 0/24, changeset 0/22, refiner 0/20, actions-aw-lint-rule-minter 0/7, actions-aw-linter-factory 0/7, daily-assign-issue-to-user 0/7, daily-cache-strategy-analyzer 0/7.
- Causes: driver_exit for lint-rule-minter, assign-issue, linter-factory. Cancelled-as-failed (collector defect, #94375 closed no fix; tracker #95200) for changeset, firewall-escape, refiner. Unknown for eslint-monster, eslint-refiner, pr-triage-agent.
- Reviewers: Matt Pocock 43/43 (7-day) vs 73/79 pooled (memory), unresolved, KEEP. Design Decision Gate 45/65 (7-day) vs 84/104 pooled, unresolved, KEEP and monitor. Impeccable 0 executed, insufficient evidence.
- Unresolved: changeset attribution; window discrepancy for the two reviewers.
- Next: file collector fix and prompt-quality issue (no-success-criteria group); per-workflow tracker for actions-aw-linter-factory.

## 2026-12-31 run (issue filed: architecture-guardian fails 20/20 in pre-agent step; no discussion, Thursday; next weekly due Mon 2027-01-04)
- Data basis: `metrics/latest.json` unchanged from 12-30 (`daily/2026-12-31.json` is identical). Partial, api fallback. Quality, token, and cost fields are null, so no quality scores. Pooled 7-day rates (12-25 to 12-31): 6,998 executed, 4,677 succeeded (66.8%).
- Bottom 10 (pooled, executed >= 3, proxy for quality since quality is null): actions-aw-lint-rule-minter 0/7, actions-aw-linter-factory 0/7, architecture-guardian 0/5 (live: 0/20 `driver_exit`), breaking-change-checker 0/5, changeset 0/22 (35 skipped), daily-* (assign-issue, byok-ollama, cache-strategy, cli-tools-tester) 0/5-7 each. Tracked underperformers: pr-sous-chef 39/891 (#92312, #93159), scooby-doo-producer 5/168 (#93263), pr-triage-agent 0/28 (#90203), eslint-monster and eslint-refiner 0/63 (#88854).
- Live attribution (`agenticworkflows logs`): architecture-guardian is a REAL failure, not the cancelled artifact. 20/20 pi-engine runs fail at step "Collect architecture metrics" (custom pre-agent shell step, `driver_exit`). Ten prior auto-issues "[aw] Architecture Guardian: failed before agent execution started" are all CLOSED; none is open. Step log not reachable with available tools, so the root cause is unverified. changeset: logs show 2 driver_exit (12-04, 12-07) and 2 success (12-03), but a 14-day window returned 0 runs, so the live count is unresolved. Do not cite changeset as either failure or cancelled until resolved.
- Prompt audit (bottom 10, deficiency categories): generic task framing and no self-assessment loop for pr-sous-chef (1902 words), scooby-doo-producer (1434), eslint-monster (989), changeset (844), architecture-guardian (1526), breaking-change-checker (2536), daily-model-inventory (3520). Stale examples for actions-aw-lint-rule-minter and actions-aw-linter-factory (3 examples each, no self-check). Low actionability: pr-triage-agent routes to `get_check_runs` (schema still has it, so the stale-tool hypothesis is NOT supported; the cause of #90203 is unknown).
- Named reviewers (pooled 7-day): Matt Pocock 73/79 (92.4%). Verdict: KEEP. Its prompt already has Success Criteria and a Completion Contract. Design Decision Gate 84/104 (80.8%). Verdict: KEEP and monitor. It has a Gate Quality Bar and Stopping Criteria, and it is not in the bottom 10. Impeccable: 0 executed in window (path-gated). Verdict: insufficient evidence, not a deprecation candidate.
- Actions: one `create_issue` for architecture-guardian (untracked, 0/20). All other items already tracked (#94375 collector, #88854, #92312, #93159, #90203, #93263). Terminal output: create_issue.
- Next run (Fri 2027-01-01): check whether #94375 merged, whether architecture-guardian's new issue has a fix path, and resolve changeset attribution with a 7-day `start_date` query.

## 2026-12-30 run (noop; no discussion, Wednesday; next weekly due Mon 2027-01-04)
- Data basis: `metrics/latest.json` (snapshot 2026-12-30T02:44Z; partial, api fallback). 384 workflows, 1,276 executed, 783 succeeded (61.4%). Token, cost, quality, and safe-output comment fields are null, so no quality scores. 7-day pool 12-24 to 12-30: 5,465 of 7,879 (69.4%).
- Per-agent (12-30 partial): pr-sous-chef 4/121 (3.3%; command-activated; #92312, #93159). scooby-doo-producer 1/24 (#93263). pr-triage-agent 0/4 (#90203). eslint-monster 0/9 and eslint-refiner 0/9 (#88854). changeset, firewall-escape, and smoke-gemini 0/9 each: cancelled-as-failed (#94375), not execution failures.
- Named reviewers, 12-30: Matt Pocock 18/18 (recovering; the tracker #93737 is closed, so no re-file), Design Decision Gate 19/24, Ponytail 17/18, Test Quality Sentinel 17/18.
- Tracker verification (`github issue_read`, parsed JSON, this run): CLOSED not_planned by expiry: #93737 (12-29T14:40Z), #94236 (main CI release alignment, 12-30T06:44Z), #94237 (12-30T06:45Z), #94517 (12-30T12:41Z). CLOSED completed: #94220 (12-30T06:34Z). OPEN: #94375, #94610, #94611, #88854, #93519, #92435.
- Corrections: #93737 is not open, so the 12-27 to 12-29 AP notes that cite it as open are stale. #94236 and #94237 closed by expiry, not fixes. Main CI release-alignment status is NOT verified this run (the main-branch run query and release-alignment search returned no usable payload after two attempts). WH to verify and re-file if main is still red.
- Actions: no issue filed. Every actionable item has an open tracker (#94375 collector, #94610 WH untracked Critical, #88854, #92312, #93159, #90203, #93263). Terminal output: noop.
- Next run (Thu 2026-12-31): check whether #94375 has merged and whether the 12-31 snapshot still counts cancelled as failed.

## 2026-12-29 run (issue filed: collector counts cancelled runs as failed; no discussion, Tuesday)
- Data basis: `metrics/latest.json` (snapshot 2026-12-29T02:55Z; window 12-28 to 12-29; partial, api fallback). 7-day pool 12-23 to 12-29: 8,374 executed, 5,767 succeeded (68.9%). Quality, token, cost, and safe-output-comment fields are null, so no quality scores.
- Bottom 10 (7-day pooled, executed >= 3, command gating excluded). Real failures: eslint-monster 0/63 (#88854), eslint-refiner 0/63 (#88854), pr-triage-agent 0/28 (#90203), scooby-doo-producer 2.9% of 139 (#93263). Cancelled-as-failed (see finding): firewall-escape 0/20, smoke-gemini 0/19, smoke-multi-pr 0/19, smoke-cursor 0/16, changeset 0/15, smoke-drive 0/15. Deficiency for pr-triage-agent: stale tool guidance, since it routes to `pull_request_read get_check_runs` and the run is rejected (#90203 open).
- Named reviewers, 12-29: Matt Pocock 11/11 (recovering; #93737 still open, keep tracking), Design Decision Gate 10/11, Ponytail 9/11, Test Quality Sentinel 9/13, Impeccable 1/1 (first execution in window). pr-sous-chef 6/119 (5%, 4th day below 10%; #92312, #93159 open).
- Finding: `metrics-collector.md` lines 316 and 380 count `cancelled` as failed. In the 30 most recent runs, cancelled = design-decision-gate 11, changeset 13, firewall-escape 9, smoke-gemini 10. This explains the 0% rates for changeset, firewall-escape, and smoke-gemini. The Design Decision Gate dip on 12-26 and 12-27 is likely the same cause (per-day unverified). No open tracker found (searched title and body). Filed one issue for this.
- Tracker check (`github issue_read`, parsed JSON): OPEN #92312, #93159, #90203, #93263, #93519, #92435, #88854, #93737, #93658. CLOSED not_planned by expiry: #93601 (12-28T06:53Z). Correction: the earlier regex read of #93263, #93519, #92435, and #88854 as CLOSED was a parse error. They are open.
- Actions: one issue filed (collector counts cancelled as failed). Terminal output: create_issue.
- Next run (Wed 2026-12-30): check whether the collector issue has merged and whether the 12-30 snapshot still counts cancelled as failed.

## 2026-12-28 run (weekly discussion published "Agent Performance Report - Week of 2026-12-28"; no issue filed)
- Data basis: `metrics/latest.json` (snapshot 2026-12-28T02:46Z; window 12-27 to 12-28; partial, api fallback). 384 workflows, 787 executed, 527 succeeded (67.0%). Token, cost, and safe-output counts null, so no quality scores and no output-count labels.
- Fleet trend (executed, partial): 12-22 82.4%, 12-23 56.0%, 12-24 81.7%, 12-25 74.2%, 12-26 68.2%, 12-27 67.4%, 12-28 67.0%.
- Pooled 12-23 to 12-28: pr-sous-chef 154/783 (19.7%), scooby-doo-producer 3/115, pr-triage-agent 0/24, eslint-monster 0/54, eslint-refiner 0/54. Top: issue-monster 560/560, pr-code-quality-reviewer 174/178.
- Named reviewers (pooled): mattpocock 117/179 (65.4%), design-decision-gate 186/239 (77.8%), ponytail 95/179 (53.1%), test-quality-sentinel 111/185 (60.0%). Impeccable 0 executed (path-gated).
- CORRECTION to the 12-27 note: "overall success ~80%" for Matt Pocock was a 14-day figure. The 6-day pooled rate is 65.4%. Redesign verdict stands.
- Tracker verification (`github issue_read`): OPEN #92312, #93159 (pr-sous-chef), #90203, #93263, #93519, #92435, #88854, #93737 (Matt Pocock, filed 12-27 by AP), #93658 (native cost and token metrics, related). CLOSED not_planned by `expires: 1d` (not fixes): #93601 (closed 12-28T06:53Z, created 12-27T04:44Z), #93328 (closed 12-27T06:42Z).
- Gating (reported separately): squad 16 total, 9 skipped, 7 action_required, 0 executed. q 5 skipped. ai-moderator 8 action_required (approval gating).
- Behavior labels: `inconsistency` only, for mattpocock (37% to 85% day to day), ponytail (34% to 75%), test-quality-sentinel (38% to 80%). Others not assessable.
- Actions: no new issue (all open items tracked, collector gap tracked by #93658). Weekly discussion published. Terminal output: create_discussion.
- Not verified this run: main CI status (WH owns it), design-decision-gate cause for 12-26 and 12-27.
- Next run (Tue 2026-12-29): no weekly due. Check #93737 and whether pr-sous-chef recovers above 50%.

## 2026-12-27 run (issue filed for Matt Pocock output-token failures; weekly discussion next due Mon 2026-12-28)
- Data basis: `metrics/latest.json` (snapshot 2026-12-27T02:39Z; window 12-26 to 12-27; partial, api fallback). 384 workflows, 858 executed, 578 succeeded (67.4%). Quality, token, cost, and safe-output counts are null, so no quality scores and no output-count labels. Run-level success is the only scored signal.
- Bottom (executed >= 3, command gating excluded): changeset 0/3, eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, pr-sous-chef 11/133 (8.3%), scooby-doo-producer 2/24 (8.3%), design-decision-gate 3/9 (33%), ponytail-reviewer 1/3. Gating, reported separately: squad and q command gating (expected).
- Named reviewers: Matt Pocock 3/3 (pooled 14-day ~80%; 12-23 28/75 and 12-24 52/61 show the earlier dip). Design Decision Gate 3/9 on 12-27 and 4/8 on 12-26, after 40/40 on 12-25. Cause not verified (run-list reads did not parse). Impeccable 0 executed (path-gated).
- Prompt audit (bottom 10 with evidence): Matt Pocock Skills Reviewer is the only named reviewer with a repeated, verifiable failure class: closed issues #93234, #92815, #92653, #92453, #91253 ("ran out of output tokens") and #92824 ("timed out"). Deficiency: low-actionability output and missing self-assessment (no output-size cap before posting). Filed one issue for it; no duplicate found by search.
- Redesign vs deprecation: Matt Pocock = redesign (output budget and self-check), not deprecation; overall success is ~80%. Impeccable = deprecation candidate (0 executed in latest snapshot, path-gated to docs). Design Decision Gate = keep pending a run-level cause for 12-26 and 12-27.
- Tracker verification (live `issue_read`): OPEN #93263, #90203, #92435, #92312, #93159, #93601, #93519, #88854. CLOSED not_planned by `expires: 1d` (not fixes): #93328, #90228, #92981, #90302.
- Correction: a prior note's claim that the Matt Pocock prompt tells reviewers to use stale check-run guidance is wrong. `create_check_run` is enabled through the `pr-review-base` import (max 1).
- Action: one issue filed (Matt Pocock output-token failures). Other items already tracked. Not filed: duplicate of existing P1s.

## 2026-12-26 run (noop; weekly discussion next due Mon 2026-12-28)
- Data basis: `metrics/latest.json` (snapshot 2026-12-26T02:48Z; window 12-25 to 12-26; partial, api fallback). 384 workflows, 1,317 runs, 891 executed, 608 succeeded (68.2% of executed), 283 failed, 398 skipped, 28 action_required. Quality, token, cost, and safe-output counts are null, so no quality scores and no output-count labels.
- Bottom (executed >= 3, command gating excluded): scooby-doo-producer 0/24, eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, pr-sous-chef 5/130 (3.8%), daily-go-test-parallelizer 4/12, design-decision-gate 4/8. Command gating (expected, excluded from scoring): squad 57/63 skipped, q 45/46 skipped.
- Trend, 13-day pooled (12-13 to 12-25): pr-sous-chef fell from about 121/126 (12-22) to 57/129 (12-23), 71/128 (12-24), 5/129 (12-25), and 5/130 (12-26). This is the main regression. Other pooled rates: mattpocock-skills-reviewer 79.7%, ponytail-reviewer 72.1%, test-quality-sentinel 72.0%, design-decision-gate 90.4%. Reviewer counts on 12-26 (3 runs each) look like a partial-collection artifact, not a trend.
- Tracker verification (`github issue_read`): OPEN #93263 (scooby-doo driver_exit), #90203 (pr-triage request rejected), #92435 (agent-job CLI failures), #92312 and #93159 (pr-sous-chef), #88854 (eslint P1), #93328 (P1 re-file for scooby-doo-producer and pr-triage-agent), #93330 (dashboard 12-26). CLOSED not_planned by `expires: 1d` (not fixes): #90228 (pr-sous-chef), #90302 (ponytail-reviewer), #92981 (main CI release alignment, closed 12-26T06:42Z), #92604 and #92607 (12-25T06:44Z). No open ponytail-reviewer tracker exists (search total 0).
- Main CI: the WH claim "main red at head dfaac7993" is stale. Sampled main runs are on head 820fa68dd, with success and in-progress conclusions and no red `Validate latest release alignment` run in the sample. Treat as unverified for the full run set; WH to confirm.
- Gating: CI approval-pending (PR-workflow `action_required` on CWI/CGO/CI/CJS/CPI) is reported separately and is not counted as agentic AR.
- Behavior labels: only `inconsistency` (mattpocock-skills-reviewer, carried from the 14-day snapshots). Over-creation, under-creation, and repetition cannot be assessed because safe-output counts are null.
- Action: no new issue. The pr-sous-chef regression and scooby-doo-producer 0/24 are already tracked (#92312, #93159, #93263, #93328). Filing duplicates adds noise. The systemic expiry-closure pattern is noted here and in shared-alerts for WH. Do not treat `expires: 1d` closure as a fix.

## 2026-12-25 run (noop; weekly discussion next due Mon 2026-12-28)
- Data basis: `metrics/latest.json` (snapshot 2026-12-25T02:47Z; window 2026-12-24T02:45Z to 2026-12-25T02:45Z; api fallback; partial). 384 workflows, 1,231 executed, 913 succeeded (74.2%). Quality, token, cost, and safe-output counts are null (observed lower bound 21), so no quality scores and no output-count labels.
- Bottom (executed >= 3, command gating excluded): eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, scooby-doo-producer 0/24, pr-sous-chef 5/129 (3.9%), daily-go-test-parallelizer 3/11. All are WH-owned groups.
- Tracker verification (`github issue_read`, top-level state): #90228, #92312 (pr-sous-chef), #90302 (ponytail-reviewer), and #88854 (eslint) are OPEN. This closes the 12-24 "could not verify" item for pr-sous-chef.
- Expired trackers: #92604, #92605, #92607, #92608 are CLOSED at 2026-12-25T06:44Z, consistent with `expires: 1d`. This is expiry, not a fix. In this window scooby-doo-producer still fails (0/24) and pr-triage-agent still fails (0/4). security-review had 0 runs, and #92608 is the dashboard. AP did not re-file; flagged in shared-alerts for WH.
- Follow-up closed: ai-moderator 30/35 (85.7%, 13 action_required) and auto-triage-issues 38/38. Neither is Critical, so the 12-24 drop is not current.
- Named reviewers: mattpocock-skills-reviewer 31/37 (83.8%); design-decision-gate 40/40 (100%); impeccable-skills-reviewer 0 executed (path-gated). Ponytail reviewer 20/37 (54.1%) and test-quality-sentinel 27/40 (67.5%) are Warning in this window. Ponytail is tracked by #90302.
- Gating, reported separately: squad 272 total, 168 skipped, 104 action_required, 0 executed. q 101 total, 100 skipped (command gating, expected).
- Behavioral labels: only `inconsistency` (mattpocock, carried from the 14-day daily snapshots). Over-/under-creation and repetition cannot be assessed while safe-output counts are null.
- Actions: none filed. Shared note added for WH. Emitting `noop`.
- Next run (Mon 2026-12-28, weekly discussion): 7-day reviewer trend from daily snapshots; check whether WH re-filed the expired P1s.

## 2026-12-24 run (noop; weekly discussion next due Mon 2026-12-28)
- Data basis: `metrics/latest.json` (= 2026-12-24 snapshot; window 2026-12-23T02:41Z to 2026-12-24T02:41Z; api fallback; partial). 384 workflows, 1,636 executed, 1,337 succeeded (81.7%). Quality, token, cost, and safe-output fields are null, so no quality scores.
- Fleet recovered from the 12-23 dip (56.0%) to 81.7%. pr-sous-chef is still the main drag: 71/128 succeeded (57 failed). The 12-23 note "largely cleared" is stale for this workflow.
- Bottom group (run-level): scooby-doo-producer 0/19, eslint-monster 0/9, eslint-refiner 0/9, pr-triage-agent 0/4, security-review 0/3. WH filed replacement P1s on 12-24. Not re-filed here.
- Named reviewers (latest snapshot): mattpocock-skills-reviewer 52/61 (85.2%), design-decision-gate 60/66 (90.9%), impeccable-skills-reviewer 0 executed (path-gated). Verdicts: Matt Pocock verdict still open (14-day pooled 80.1%; earlier runs flip between KEEP and REDESIGN, and the self-check gap is low priority). Design Decision Gate KEEP (89.2% pooled). Impeccable insufficient data.
- Tracker verification: #92074 (main CI red, release alignment) is now CLOSED (2026-12-24T06:44Z). #88854 (eslint P1) is OPEN, but its 0/9 basis is current, not stale. pr-sous-chef trackers could not be verified (search hits were integrity-filtered).
- Output: noop. Weekly discussion is not due until Mon 2026-12-28.
- Data basis: `metrics/daily/2026-12-23.json` (= latest.json; window 2026-12-22T02:41Z to 2026-12-23T02:41Z; api fallback; partial). Last complete day used for comparison: 12-22.
- Fleet, 12-22 to 12-23: executed 1,754 to 2,092; success 1,445 to 1,172; failed 309 to 920; action_required 89 to 199. Largest drops: pr-sous-chef 121/126 to 57/129, ponytail-reviewer 64/77 to 26/76, ai-moderator 131/142 to 94/103, auto-triage-issues 80/81 to 31/51, mattpocock-skills-reviewer 60/74 to 28/75, test-quality-sentinel 58/76 to 29/77, ponytail-sec-reviewer 62/74 to 34/76, smoke-work-queue-worker 41/44 to 18/44.
- Run-list check (last 100 runs per workflow, `structuredContent.workflow_runs.workflow_runs`): failures cluster 12-22 17:00Z to 02:00Z. pr-sous-chef had 7 ok and 37 failed in that span, then about 6 ok per hour from 02:00Z. ponytail-reviewer failures are mostly in 12-22 15:00-23:00Z. Cancelled runs are 1 of 100, so the drop is not the cancelled-as-failed artifact. Window-aligned sample counts match metrics (ponytail about 50 failures).
- Earlier mismatch was my error: I bucketed sample runs by calendar day, not the metrics window. Not a collector fault.
- Already tracked, not re-filed: per-run trackers #92155, #92114 (Ponytail), #92154, #92127 (Test Quality Sentinel), #92131, #92115 (Matt Pocock), #91899 (auto-triage). WH covers the systemic gate failures and CI red (release alignment).
- WH P1s #91630 to #91633 were closed not_planned on 12-23 about 05:14Z by github-actions[bot] under `expires: 1d` (workflow-health-manager.md line 28). This is expiry, not a fix.
- Unverified: ai-moderator and auto-triage-issues drops were not sampled. ai-moderator has no open tracker. Check in next run.
- Decision: noop. The failure cluster has largely cleared, and existing trackers cover it.

## 2026-12-20 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-19T02:39Z to 2026-12-20T02:39Z), `collection_status: partial`, `github_api_fallback`. 382 workflows, 1,202 executed, 924 succeeded (76.9%; 12-19 was 75.3%). Quality, token, cost, and safe-output fields are null, so no quality scores and no output-count labels. Run-level success is the only scored signal.
- Bottom (executed >= 3, command gating excluded): code-scanning-fixer-worker 0/18, daily-go-test-parallelizer 0/11, scooby-doo-dispatcher 0/23, smoke-work-queue-worker 0/17, eslint-monster 0/6, smoke-work-queue-monitor 0/4, pr-triage-agent 0/4. All are WH-owned. eslint-refiner recovered to 5/6.
- Verified via `issue_read`: #90006 and #90008 CLOSED not_planned 2026-12-19T06:40Z. #90719 (WH claim-group P1, replacing them) is OPEN. #88854 is OPEN at the top level; a nested `CLOSED` string in the raw response is not the issue state. #90294 is OPEN and remains a hypothesis only.
- Reviewer correction: the 12-19 "14-day pooled" view hid a recovery and a 12-20 dip. Ponytail Reviewer 12-17 to 12-19 was 127/143 (88.8%), and 12-20 was 23/32 (71.9%). Test Quality Sentinel 12-17 to 12-19 was 128/154 (83.1%), and 12-20 was 25/35 (71.4%). Mattpocock 26/32 (81.3%). Design Decision Gate 37/44 (84.1%). Treat the 12-20 dip as one day, not a confirmed trend.
- Tracker correction: the grouped reviewer issue `aw_rvw01` (filed 12-14 per prior notes) is not visible in search. Open per-run "reported incomplete result" issues exist instead: Ponytail #90676, #90706 (plus #90302 failed jobs); Test Quality Sentinel #90677, #90707. Cite these. Do not re-file.
- Behavioral labels: only `inconsistency` (Matt Pocock; daily success 65% to 98% over 14 days). Over-/under-creation, repetition, and scope-creep cannot be assessed while safe-output counts are null.
- Gating, reported separately: squad 367 total, 291 skipped, 73 action_required, 3 executed. q 143 total, 143 skipped (command gating, expected). ai-moderator 4 action_required. pr-specification-reviewer 3 action_required.
- Actions: none filed. Weekly discussion is due Mon 2026-12-21, so none was created today. Emitted `noop`.
- Next run (Mon 2026-12-21, weekly discussion): 7-day reviewer trend from daily snapshots; recheck #90719 and #88854 state. File is about 63 KB of the 100 KB limit; trim superseded entries (12-09 to 12-12) if the push_repo_memory size check fails.

## 2026-12-19 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-18T02:37Z to 2026-12-19T02:37Z), `collection_status: partial`, `github_api_fallback`. 381 workflows, 1,780 runs, 1,095 executed, 824 succeeded (75.3%). Quality, token, cost, and safe-output fields are null, so no quality scores and no quality-based bottom-10. Run-level success is the only scored signal. 14-day pooled ecosystem rate 80.4%.
- Bottom (executed >= 3, command gating excluded): eslint-monster 0/3, eslint-refiner 0/3, smoke-work-queue-monitor 0/4, daily-go-test-parallelizer 0/11, code-scanning-fixer-worker 0/18, scooby-doo-dispatcher 0/24, smoke-work-queue-worker 0/29. All sit in WH-owned groups. Failures are attributed to the shared `Finish work queue claim` step in WH notes; this run did not re-verify job logs (integrity-filtered). No prompt-deficiency category has cited evidence.
- Named reviewers (14-day daily snapshots, 12-06 to 12-19):
  - Matt Pocock Skills Reviewer: 23/27 (85.2%) on 12-19; 14-day pooled 560/659 (85.0%); daily range 65% (12-07) to 94% (12-09). Pattern: inconsistency. Keep REDESIGN from 11-22. Output-budget cause remains an unverified hypothesis.
  - Impeccable Skills Reviewer: 0 runs on 12-19; 6/6 across 14 days. Sample too small for a verdict. Keep the redesign-vs-deprecation question open.
  - Design Decision Gate: 29/29 on 12-19; 14-day pooled 657/708 (92.8%). KEEP.
- Behavioral labels: only `inconsistency` (Matt Pocock). Over-/under-creation and repetition cannot be assessed while safe-output counts are null.
- Coordination: #90006 (claim group) and #90008 (DGTP) are CLOSED `not_planned`, yet smoke-work-queue-worker is 0/29 and daily-go-test-parallelizer is 0/11. Metrics have not improved. AP does not re-file; flagged in shared-alerts for WH to reopen or re-decide.
- Actions: none filed. The quality-based audit is blocked by null data, and the remaining failures belong to WH. Emitting `noop`.
- Next run (Mon 2026-12-21, weekly discussion): retry quality data; check whether #90006 and #90008 state changed.

## 2026-12-18 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-17T02:43Z to 2026-12-18T02:43Z), `collection_status: partial`, `github_api_fallback`. 381 workflows, 2,990 runs, 1,471 executed, 1,161 succeeded (78.9%). Quality, token, cost, and safe-output fields are null for all 381 workflows, so no quality scores and no quality-based bottom-10. Run-level success is the only scored signal.
- Bottom by run success (executed >= 3, command gating excluded): code-scanning-fixer-worker 0/18, smoke-work-queue-worker 0/12, scooby-doo-worker 0/12, smoke-work-queue-monitor 0/4, security-review 0/3, smoke-claude-routed-anthropic 0/3, daily-go-test-parallelizer 2/11 (18%), scooby-doo-dispatcher 5/23 (22%), then seven workflows at 1/3 (33%, low sample). Top (100%): issue-monster 94/94, daily-trajectory-grader-implementer 48/48, aw-failure-investigator 48/48, auto-triage-issues 26/26.
- Zero-success group is recent, not the long-running reviewer pattern: code-scanning-fixer-worker was 18/18 in the 12-15 snapshot and 11/12 in 12-16, then 0/0 and 0/18. smoke-work-queue-monitor went 4/4 to 0/4 in 12-17. WH (run 50224794112) covers the same workflows and the `Finish work queue claim` failure. No duplicate filed. Failures sit in job steps and logs (integrity-filtered, HTTP 403 DIFC), not in prompt text.
- Prompt audit: no deficiency category has cited prompt evidence this run. Quality scores are null and the bottom group fails in job steps.
- Reviewer verdicts (run-level, 12-05 to 12-18 snapshots):
  - Matt Pocock Skills Reviewer: 94.9% on 12-18 (56/59), but daily success ranges 65% (12-07, 49/75) to 98% (12-12). Pattern: inconsistency. Keep REDESIGN from 11-22. Output-budget deficiency is a hypothesis (13.7 KB prompt; "ran out of output tokens" issue titles #89858 and #89861 seen in search, unverified against logs).
  - Impeccable Skills Reviewer: 2/2 on 12-18. Sample too small for a verdict; keep under review.
  - Design Decision Gate: 63/66 (95.5%) on 12-18; daily floor 73% (12-09). KEEP.
- Behavioral labels: only `inconsistency` (Matt Pocock). Over-/under-creation and repetition cannot be assessed because safe-output counts are null.
- Actions: none filed. Shared note added for WH and this run. Emitting `noop`.
- Next run (Mon 2026-12-21, weekly discussion): decide on the expires:1d maintainer question, and confirm the zero-success cluster after WH review.

## 2026-12-17 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-16T02:39Z to 2026-12-17T02:39Z), `collection_status: partial`, `github_api_fallback`. 385 workflows, 232 with runs. 2,846 runs, 1,323 executed, 1,097 succeeded (82.9%). Quality, token, cost, and safe-output fields are null, so no quality scores and no pattern labels.
- Reviewer regression persists. Pooled 12-13 to 12-17: ponytail-reviewer 77.2% (169/219), test-quality-sentinel 76.1% (169/222), versus 90.6% and 79.2% over 12-07 to 12-12. Root cause unverified. Routed to WH in shared-alerts.
- Corrections, verified 2026-12-17: #88854 (eslint P1) and #89207 (credit limit) are CLOSED, so the OPEN states in memory were stale.
- Bottom (executed >= 3, non-command): code-scanning-dispatcher 0/6 (no open dispatcher tracker found; WH to file), scooby-doo-dispatcher 0/23 (no open tracker; WH-owned), daily-go-test-parallelizer 1/11 (covered by #89649 and #89580), front-page-copy-guard 1/5, visual-regression-checker 8/13 (61.5%), pr-specification-reviewer 159/199 (79.9%, 9 action_required). Top (24h, 100%): issue-monster 94/94, auto-triage-issues 71/71, design-decision-gate 69/69, ai-moderator 61/61.
- Gating, reported separately: squad 453 total, 107 action_required, 0 executed. q 196 total, 196 skipped (command gating, expected).
- Actions: none filed. Shared note added for WH. Emitted `noop`.
- Next run (Mon 2026-12-21, weekly discussion): 7-day reviewer trend, scooby and code-scanning-dispatcher tracker status.

## 2026-12-16 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-15T02:38Z to 2026-12-16T02:38Z), `collection_status: partial`, `github_api_fallback`. 381 workflows, 265 with runs. Quality, token, cost, and safe-output fields are null, so no quality scores and no pattern labels.
- Correction to 12-15: the ponytail and test-quality "recovery" is superseded. Pooled 12-13 to 12-16 is ponytail 118/162 (72.8%) and test-quality 121/164 (73.8%), versus 90.6% and 79.2% over 12-07 to 12-12. The 12-16 window is 32/42 (76.2%) and 33/41 (80.5%). The regression persists and is not a one-day artifact. Root cause unverified (step logs integrity-filtered).
- Tracker check: `search_issues` for the reviewer signature returned only integrity-filtered items, so the `aw_rvw01` grouping is still unconfirmed. No duplicate filed.
- Verified via `issue_read`: #88856 (scooby P1) and #88858 (dashboard 12-15) CLOSED not_planned 2026-12-16T06:05Z. #88857 (eight dispatch-failure workflows) also CLOSED not_planned 2026-12-16T06:05Z, though WH notes list it as still open. #88854 (eslint P1) is still OPEN with a stale 0/9 count (latest 4/9 refiner, 0/9 monster). #89207 (credit limit) OPEN.
- Scooby: 0/24 in the 24h window and 0/24 on 12-16 (daily). Latest run 49711824728 check was blocked (run metadata parse and logs integrity-filtered), so the failing step is not re-verified here.
- Bottom (executed >= 3, non-command): scooby-doo-dispatcher 0/24, eslint-monster 0/9, eslint-refiner 4/9 (44%), ponytail-reviewer 76.2%, test-quality-sentinel 80.5%, mattpocock-skills-reviewer 80.5%. Design Decision Gate 57/62 (91.9%), auditor 21/23 (91.3%), pr-specification-reviewer 87.9% (157 executed).
- Top (24h, 100%): pr-sous-chef 105/105, issue-monster 84/84, auto-triage-issues 42/42.
- Gating, reported separately: squad 371 total, 262 skipped, 109 action_required, 0 executed. q 147 total, 146 skipped, 0 executed (command gating, expected). ai-moderator 12 action_required; pr-specification-reviewer 9 action_required.
- Actions: none filed. Shared note added for WH with the reviewer regression and the corrected tracker states. Emitted `noop`.
- Next run (Mon 2026-12-21, weekly discussion): 7-day reviewer trend, scooby, and eslint rates.

## 2026-12-15 run (noop; weekly discussion next due Mon 2026-12-21)
- Data basis: `metrics/latest.json` 24h window (2026-12-14T02:45Z to 2026-12-15T02:45Z), `collection_status: partial`, `github_api_fallback`. 1,436 executed runs across 213 workflows, 1,233 succeeded (85.9%). Daily trend 11-30 to 12-15: 79.6-87.9% except 12-09 at 64.1%. Quality, token, cost, and safe-output fields are null, so no quality scores and no pattern labels.
- Bottom 10 (executed >= 3, success rate; most samples are 3-9 runs): eslint-monster 0/9 and eslint-refiner 0/9 (failing steps `agent :: Run ESLint factory pre-check`, and `work_queue_prepare_persist_eslint_memory_0` / `safe_outputs`). scooby-doo-dispatcher 1/24 (4.2%; failing step `agent :: Prepare scooby-snack issue work`, WH-owned). Then daily-graft-intelligence, daily-security-observability, daily-workflow-security-model, eslint-miner, issue-triage-agent, jsweep, spec-extractor, squad-game-planner, workflow-normalizer at 1/3 each (too small to classify).
- Prompt-deficiency classification: none evidenced for the bottom group. Failures cluster at pre-agent, safe-output, or failure-handling steps. Those are infrastructure or integrity-filtered logs, so prompt wording is not the cause.
- Named candidates: Matt Pocock Skills Reviewer 49/61 (80.3%), 14-day band 79-88%, avg 854s. Keep and monitor; consider redesign only if it stays under 80%. Design Decision Gate 63/66 (95.5%); 30-day 989/1105 (89.5%). Keep. Impeccable Skills Reviewer 21/21 over 17 active days, last run 12-13. Path-filtered on docs/src, so low volume is not underperformance. No deprecation case.
- Ponytail Reviewer 53/59 (89.8%) and Test Quality Sentinel 51/60 (85.0%) recovered on 12-15 from 11/24 and 12/24 on 12-14. One day of data; confirm on the next run before closing the 12-14 `aw_rvw01` grouping.
- Tracker check: an open-issue search for the reviewer signature returned 4 integrity-filtered items, so open-tracker status is unconfirmed. No issue filed.
- Actions: none filed. Emitted `noop`.
- Next run: weekly discussion Mon 2026-12-21. Recheck ponytail and test-quality 24h rates, eslint, and scooby WH trackers.

## 2026-12-14 run (weekly discussion published; 1 grouped issue filed)
- Data basis: `metrics/latest.json` 24h window (2026-12-13T02:50Z to 2026-12-14T02:50Z), `collection_status: partial`, `github_api_fallback`. 1,686 runs, 1,076 executed, 905 succeeded (84.1%). Daily trend 12-05 to 12-14: 79.6-85.7%, except 12-09 at 64.1%. Quality, token, cost, and safe-output fields are null, so no quality scores and no pattern labels.
- Corrections, verified via `issue_read` this run: #85571 (eslint tracker) is CLOSED not_planned 2026-12-09T14:42Z, so the "current open tracker" note is stale. #86623, #86624, #86625 CLOSED 2026-12-11T04:56Z. #87048, #87050, #87051 CLOSED 2026-12-12T06:50Z. #87449 CLOSED 2026-12-12T14:40Z.
- Eslint failing step corrected (from current runs; the "activation" attribution is stale): eslint-monster fails at `agent :: Run ESLint factory pre-check` (9/9 in 24h). eslint-refiner fails at `work_queue_prepare_persist_eslint_memory_0 :: Prepare isolated Claim adapter context` and `safe_outputs :: Process Safe Outputs` (9/9). Root cause unverified (step logs integrity-filtered).
- ponytail-reviewer 11/24 (45.8%) and test-quality-sentinel 12/24 (50.0%) in 24h. Shared signature confirmed at step level: 9/9 and 10/10 sampled failed PR runs fail only at `conclusion :: Handle agent failure`, while agent, detection, and safe_outputs pass. Cause within that step unverified. One grouped issue filed (temp id aw_rvw01).
- Scooby: 11 of its 12 latest scheduled runs failed (latest 49290005760, 2026-12-14T12:49Z). Failing steps: `agent :: Prepare scooby-snack issue work` and `safe_outputs :: Process trusted work queue controls`. WH-owned, not refiled.
- Gating, reported separately: squad 220 total, 164 skipped, 56 action_required, 0 executed. q 71 skipped, 0 executed (command gating, expected). ai-moderator 7 action_required.
- Top (24h, 100%): pr-sous-chef 107/107, issue-monster 85/85, aw-failure-investigator 48/48, daily-trajectory-grader-implementer 48/48, smoke-work-queue-worker 44/44.
- Next run: check scooby and reviewer step-level rates, and whether WH picks up aw_rvw01.

## 2026-12-13 run (noop; weekly discussion due Mon 2026-12-14)
- Data basis: `metrics/latest.json` 24h window (2026-12-12T02:47Z to 2026-12-13T02:47Z), `collection_status: partial`, `github_api_fallback`. 1,981 runs, 1,175 executed, 986 succeeded (83.9%). 10-day trend is 80-86% excluding 12-09 (64.1%). Quality, token, cost, and safe-output fields are null, so no quality scores.
- Bottom (executed >= 3, non-command): pr-projections 0/3 (first seen in this snapshot, low sample); eslint-monster and eslint-refiner 0/9 each (unchanged); scooby-doo-dispatcher 1/23 (4.3%).
- New signal: ponytail-reviewer 22/37 (59.5%) and test-quality-sentinel 25/39 (64.1%), down from about 90% on 12-07 to 12-12. Both fail on the same pull_request timestamps (04:44Z run 49068118591 and 49068118458; 00:24Z 49045465066 and 49045464998), which suggests a shared cause. `get_job_logs` is integrity-filtered, so the root cause is unverified.
- Top: pr-sous-chef 109/109, issue-monster 87/87, auto-triage-issues 50/50, aw-failure-investigator 48/48.
- Gating, reported separately: squad 107 action_required and 234 skipped, 0 executed (approval/trigger gating, not scored). q 84 skipped (command gating, expected). Action_required outside squad: ai-moderator 5, pr-specification-reviewer 4.
- Tracker check: title searches for scooby, eslint, and pr-projections were integrity-filtered (about 30 items removed per query), so open-tracker status is unconfirmed.
- Pattern labels: none assigned. Output counts are null.
- Actions: none filed. Emitted `noop`.
- Next run (Mon 2026-12-14): weekly discussion with 7-day trend. Recheck ponytail-reviewer and test-quality-sentinel 24h rates, pr-projections, and the squad action_required count.

## 2026-12-12 run (noop; weekly discussion due Mon 2026-12-14)
- Data basis: `metrics/latest.json` partial window (2026-12-11T02:43Z to 2026-12-12T02:43Z, 19.16 of 24 h), `collection_status: partial`, `github_api_fallback`. 378 workflows, 2,083 completed runs, 1,068 executed, 903 succeeded (84.6% of executed; was 84.2% in the 12-11 window). Quality, token, cost, and safe-output fields are null, so no quality scores.
- Bottom (executed >= 3, non-command): eslint-monster 0/9 and eslint-refiner 0/9 (unchanged, Critical); scooby-doo-dispatcher 1/19 (5.3%; was 3/23 on 12-11, so the 24h basis differs); auditor 13/19 (68.4%, Warning; matches WH). Four Critical 1/3 workflows (daily-graft-intelligence, daily-security-observability, issue-triage-agent, squad-game-planner) are small-sample.
- Top: issue-monster 69/69, auto-triage-issues 46/46, aw-failure-investigator 39/39, daily-trajectory-grader-implementer 38/38, pr-sous-chef 83/85 (97.6%).
- Gating, reported separately: squad 348 runs, 248 skipped and 100 action_required, 0 executed (approval/trigger gating, not scored). q 155 runs, 0 executed (command gating, expected). Action_required outside squad is 2 runs (ai-moderator, pr-specification-reviewer). No CI-workflow approval-pending runs appear in the metrics.
- Pattern labels: none assigned. Output counts are null, so over-creation, under-creation, repetition, and scope-creep cannot be assessed. Scooby and eslint failures are reliability issues owned by WH, not inconsistency labels.
- Tracker verification: not repeated this run; WH owns the P1 trackers. Actions: none filed. Emitted `noop`.
- Next run: weekly discussion due Mon 2026-12-14 with 7-day trend data if daily snapshots permit. Recheck scooby and eslint 24h rates and the squad action_required count.

## 2026-12-11 run (noop; no new discussion or issue)
- Data basis: `metrics/latest.json` 24h partial window (2026-12-10T02:48Z to 2026-12-11T02:48Z), `collection_status: partial`, `github_api_fallback`. 2,455 runs summed from `workflow_runs.total`, 84.2% ecosystem success, 56 workflows with executed >= 3. Quality, token, cost, and safe-output attribution are null, so no quality scores.
- Bottom (24h, executed >= 3, non-command): eslint-monster 0/6 and eslint-refiner 0/6 (both Critical); scooby-doo-dispatcher 3/23 (13.0%; was 1/23 on 12-10). Auditor 17/24 (70.8%, Warning): 1/24, 0/24, 0/24 on 12-08 to 12-10, so recovery is one window and unstable. Mattpocock 29/40 (72.5%; 10-day pooled 83.9%). Design Decision Gate 41/49 (83.7%; 10-day pooled 90.0%). Impeccable 1/1 (insufficient data).
- 10-day pooled rates (`metrics/daily/`, 11-30 to 12-11): scooby 51.6% but 6/69 (8.7%) over 12-08 to 12-11. eslint pair 0/51 each. Auditor 50.5%. Visual-regression-checker 29.7%. ai-moderator 74.5%. auto-triage-issues 80.3%, with a day-to-day swing (12/19 on 12-08, 51/52 on 12-11).
- Tracker check (`issue_read`, 2026-12-11): WH P1 trackers #86623 (scooby), #86624 (eslint pair), and #86625 (Auditor) are all CLOSED not_planned at 04:56:35Z to 04:56:39Z, about 24h after filing (`expires: 1d`). Their failure classes are still in the latest window. No open tracker for these three was visible. Integrity filtering removed the rest of the search results, so absence is not confirmed.
- Corrections: the 12-10 "Auditor 0/24 (unchanged)" basis is superseded by 17/24 in the latest window. "eslint 0/9" is 0/6 in the latest window.
- Pattern labels (profile data only; output counts null): `inconsistency` candidate auto-triage-issues (small sample). Over-creation, under-creation, and scope-creep cannot be assessed. Repetition is not classified because duplicate-issue counts are not in profile data; WH reports duplicate Auditor and firewall-escape trackers, unverified here.
- Actions: none filed. The `expires: 1d` decision is still open (since 11-22), and WH owns re-filing failure trackers. Emitted `noop`.
- Next run: weekly discussion due Mon 2026-12-14. Recheck scooby and eslint 24h rates, whether WH re-files P1 trackers, and whether the expiry decision moved.

## 2026-12-10 run (noop; no new discussion or issue)
- Data basis: `metrics/latest.json` 24h partial window (2026-12-09T02:48Z to 2026-12-10T02:48Z), `collection_status: partial`, `github_api_fallback`. 2,394 runs, 1,238 executed, 81.2% ecosystem success. The 12-09 value (64.1%) used a different window and cohort, so it is not a trend. Quality, token, cost, and safe-output attribution are null, so no quality scores.
- Bottom (24h, executed >= 3, non-command): auditor 0/24 (unchanged; `Collect failure evidence`); eslint-monster 0/9 and eslint-refiner 0/9 (unchanged); scooby-doo-dispatcher 1/23 (4.3%; was 2/23); visual-regression-checker 0/2 (was 6/9; sample too small to call). Recovered: auto-triage-issues 26/29 (89.7%; was 20/23); mattpocock-skills-reviewer 37/40 (92.5%).
- Tracker verification: `github search_issues` for the scooby, Auditor, and eslint titles returned no visible items. Matching hits (including #85809) were integrity-filtered. WH-filed P1 trackers are therefore unverified from this run, not treated as open or closed. Not bypassed.
- Safe-output attribution: only the create_pull_request count (17 PRs) is present; issues, comments, and discussions are null.
- Actions: none filed. WH owns the Auditor, scooby, and eslint trackers; filing duplicates would add noise. Emitted `noop`.
- Next run: recheck scooby and Auditor 24h rates; verify WH trackers if they become visible; the weekly report is due Monday 2026-12-14.

## 2026-12-09 run (noop; no new discussion or issue)
- Data basis: `metrics/latest.json` 24h window (2026-12-08T02:42Z to 2026-12-09T02:42Z), `collection_status: partial`, `github_api_fallback`. 2,899 runs, 64.1% ecosystem success. Quality, token, cost, and safe-output attribution are null, so no quality scores.
- Bottom (24h, executed >= 3, non-command): auditor 0/24 (was 1/24 in the 12-08 window; failing step `Collect failure evidence`); scooby-doo-dispatcher 2/23 (8.7%; was 9/24); eslint-miner 0/3, eslint-monster 0/9, eslint-refiner 0/9; visual-regression-checker 6/9 (66.7%). Other rates: mattpocock-skills-reviewer 31/33 (93.9%), ai-moderator 42/47 (89.4%), auto-triage-issues 20/23 (87.0%), contribution-check 6/6.
- Command/mention `smoke-*` workflows show high `failed` counts, but WH reports that metrics count `cancelled` pull_request runs as failed. Treated as provisional, not scored here.
- Tracker verification (`issue_read`, 2026-12-09): #85809 (scooby P1) CLOSED not_planned 2026-12-09T06:53:30Z; #85811 (WH dashboard 12-08) CLOSED not_planned 06:53:33Z; #85571 (eslint) OPEN; #82710 CLOSED 12-08T03:33Z; #83741 CLOSED 12-08T16:40Z; #85797 CLOSED 12-08T16:40Z; #85775 CLOSED 12-08T19:57Z; #84346 CLOSED 12-06.
- Closure intervals: 12.5h to 26h for 12-08 trackers, 5 to 7 days for #83741 and #82710. The "expires: 1d" attribution does not fit every closure, and the closing actor is not readable here. Treat as a hypothesis, not a cause.
- Open scooby tracker: none. `repo:github/gh-aw scooby-doo-dispatcher in:title` (20 most recent) returned only closed items; #85809 is the newest P1 and is CLOSED not_planned. WH to refile. Not filed here: failure classes are WH-owned.
- Actions: none filed. Correction for WH posted in `shared-alerts.md`.
- Next run: recheck #85571; check whether WH files a scooby tracker; recheck Auditor and scooby 24h rates.

## 2026-12-08 run (noop; no new discussion, the weekly report was published 12-07)
- Data basis: `metrics/latest.json` 24h partial window (2026-12-07T02:46Z to 2026-12-08T02:46Z): 376 workflows, 2,861 runs summed, 79.6% ecosystem success (1,410 executed, 1,123 succeeded in the daily series). Quality, token, cost, and safe-output fields are null (unavailable, not zero), so no quality scores this run.
- Bottom (24h, executed >= 3): visual-regression-checker 0/6; eslint-monster 0/9; eslint-refiner 0/9 (both at `activation`); auditor 1/24 (4.2%, was 14/24 on 12-07; failures at `Collect failure evidence`); daily-documentation-diagram, daily-squid-image-scan, eslint-miner, issue-triage-agent, safe-output-health, smoke-copilot-aoai-entra 1/3 each (small samples). Next below: scooby-doo-dispatcher 9/24 (37.5%, 23/23 on 12-07; new regression, tracked by WH).
- Trackers verified via `github issue_read`: #82710 CLOSED not_planned 2026-12-08T03:33Z; #84346 CLOSED not_planned 2026-12-06T14:52Z; OPEN: #83741 (auto-triage), #85571 (eslint), #85797 and #85775 (VRC).
- Unverified (integrity-filtered, not bypassed): a `search_issues` hit for scooby-doo-dispatcher returned only #85809, which is filtered. Treat as a possible existing tracker. The 12-07 plumbing issue (conclusion/activation) did not appear in title searches, but filtered results mean absence is unconfirmed.
- Auditor duplicates: open "[aw] Failed jobs: Auditor" search total_count 68 (12-08 note said 58). Consolidation stays with Workflow Health.
- Pattern labels (count-only rule; output counts null): inconsistency candidates auto-triage-issues (29% to 92% day to day), scooby-doo-dispatcher (100% to 38% in one day). No over-creation or under-creation call possible.
- Gating, not failures: squad 102 `action_required` (approval gating, pull_request_review_comment events, per prior verdict).
- Actions: none filed. The Auditor and scooby failures are WH-owned and already tracked or possibly tracked, and filing duplicates would add noise. Emitted `noop`.
- Next run: resolve #85809 status if readable; recheck scooby 24h rate, Auditor 24h rate, and whether the 12-07 plumbing issue exists.

## 2026-12-07 run (published: discussion "Agent Performance Report - Week of 2026-12-07"; issues filed: conclusion/activation plumbing (replaces closed #77984), eslint pair (replaces closed #84346); comment on #82710 blocked by schedule target)
- Data basis: `metrics/latest.json` 24h partial snapshot (2026-12-06T02:44Z to 2026-12-07T02:44Z, 376 workflows, 1,222 executed, 80.8% success). Quality, engagement, token, and cost fields are null, so no quality scores this run.
- Bottom 10 (24h, executed >= 3): eslint-monster 0/9; eslint-refiner 0/9 (both fail at `activation`); auditor 14/24 (19 of last 25 failed, all at `Collect failure evidence`); auto-triage-issues 3/7 (`conclusion` 5/5); smoke-claude-dynamic 1/5; code-scanning-dispatcher 4/6; daily-security-red-team 2/3; mattpocock 49/75; test-quality-sentinel 54/77; pr-code-quality-reviewer 56/75.
- Verdicts: Matt Pocock KEEP (prompt has Success Criteria, Investigation Budget; failures are plumbing). Impeccable KEEP, insufficient data (18/18 but small sample). Design Decision Gate KEEP (98% 24h, 90% 9-day).
- Prompt-deficiency classes: eslint pair = missing self-assessment loop and rubric (only matters after activation is fixed). Auditor, auto-triage, smoke-claude = not prompt issues; failures are pre-agent or conclusion-job.
- Trackers (issue_read): #84346 CLOSED not_planned 2026-12-06T14:52Z (the earlier "OPEN" note is stale); #77984 CLOSED not_planned 2026-11-16 (pattern recurs); #82710 OPEN (Auditor); #83741 OPEN (auto-triage); #81203 CLOSED 12-03; #78066, #79418 CLOSED not_planned.
- Actions: discussion published; 2 issues queued (plumbing consolidated; eslint pair replacement). add_comment to #82710 rejected (schedule trigger has no comment target). Evidence carried in the discussion.
- Next run: check whether the two new issues are open; check whether Auditor 24h rate moved from 14/24; confirm Matt Pocock conclusion-job rate.
- Open: maintainer decision on `expires: 1d` (auto-closes trackers at 24h; recommended 09-21, 11-14, 11-21). Output-quality sampling still blocked by integrity filter.

## 2026-12-06 run (published: weekly discussion "Agent Performance Report - Week of 2026-12-06"; 1 issue, aw_vrc01 for VRC prompt quality; both accepted for downstream application)
## 2026-12-06 run (published: weekly discussion "Agent Performance Report - Week of 2026-12-06"; 1 issue, aw_vrc01 for VRC prompt quality; both accepted for downstream application)
- Data basis: `metrics/latest.json` (2026-12-06T03:03Z). Run counts are complete for the 24h API window (1,198 executed, 85.7% success). Logs are partial (32 batches hit the deadline). Quality and engagement are null, so no quality score. 9-day pooled rates use `metrics/daily/` 11-26 to 12-06.
- Bottom 10 (24h, executed >= 3): eslint-monster 0/6; eslint-refiner 0/6; visual-regression-checker 1/7 (9-day 12/27); auto-triage-issues 2/7 (9-day 78/109); ai-moderator 56/72; mattpocock 54/65; code-scanning-dispatcher 5/6; daily-go-test-parallelizer 10/12; pr-specification-reviewer 98/113; test-quality-sentinel 60/67.
- Verdicts: Matt Pocock KEEP (9-day 91.3%; Completion Contract L85, Success Criteria L97, Investigation Budget L107 exist; the 11-22 REDESIGN verdict is superseded). Impeccable insufficient data (6/6 over 9 days, 0 runs in 24h, path-gated; no redesign or deprecation call). Design Decision Gate KEEP (9-day 92.7%).
- Trackers (issue_read): #84346 OPEN (eslint group); #83741 OPEN (auto-triage); #84840 CLOSED not_planned 12-06T12:41Z, so the WH 12-06 "open" listing is stale; #84823, #84843, #84814 CLOSED; #83577 CLOSED 12-05; #84487 CLOSED 12-06T01:06Z.
- Pattern labels (judgment from rates; run-level variance not checked): inconsistency candidates auto-triage-issues, ai-moderator, visual-regression-checker. Output counts are null, so over- and under-creation cannot be assessed.
- Actions (accepted for downstream application, not separately verified on GitHub): weekly discussion; VRC prompt-quality issue (aw_vrc01).
- Next run: check whether aw_vrc01 was created and whether the VRC rate moved; note the count of VRC runs since 12-06.
- Open: maintainer decision on `expires: 1d` for WH trackers (recommended 09-21 and 11-14). Token outliers (24h): daily-go-test-parallelizer ~1.5M per run; auto-triage-issues ~448K per run; ponytail-reviewer ~190K per run.

## 2026-12-05 run (noop)
- Data basis: `metrics/latest.json` (2026-12-05T03:01Z), `collection_status: partial` (22.7 of 24 h). The snapshot has no quality score, so the ranking uses executed-run success rate (25 workflows with executed >= 3). Output-quality sampling was not done. Live reads were integrity-filtered (ai-moderator title search 10 of 10 removed; Matt Pocock search 6 of 6 removed), so absence of trackers is inconclusive.
- Bottom 10 by success rate: eslint-monster 0/3, eslint-refiner 0/3, visual-regression-checker 0/3, contribution-check 2/5 (40%), ai-moderator 17/29 (58.6%), auto-triage-issues 9/13 (69.2%), pr-specification-reviewer 60/73 (82.2%), avenger 11/13 (84.6%), test-quality-sentinel 51/59 (86.4%), design-decision-gate 30/34 (88.2%). Matt Pocock 49/54 (90.7%) ranks 11th.
- **ai-moderator timeout hypothesis not supported.** Audited 47511182728 (failure): 3.0 s, 0 turns, `timeout_detected: false`. Audited 47520548893 (success): 28.0 s. The 3,270 s average is driven by outliers. Failures cluster on 12-05 pull_request runs (09:50–10:47Z). Root cause is unverified: the audit output has no error text. Route to Workflow Health.
- Prompt deficiency classes (source marker counts are weak evidence):
  - eslint-monster, eslint-refiner: no prompt deficiency. Failures are in plumbing (`work_queue_prepare_persist_eslint_memory_0`, `safe_outputs`). Covered by the 12-04 issue.
  - contribution-check: no prompt deficiency evidence. Failing step `Execute GitHub Copilot CLI`. Covered by the 12-04 issue.
  - visual-regression-checker: generic framing, no self-check, no rubric (0/0/0/0). Tracked by Workflow Health (#82671).
  - ai-moderator: not a prompt issue (early failure, 0 turns). Already has a Final Self-Check (L261).
  - auto-triage-issues: missing self-assessment loop; 22 KB prompt; expired-tracker repetition (existing).
  - pr-specification-reviewer: missing self-check (0/0/0/1). Actionability not assessed.
  - avenger: generic framing; no self-check or rubric (0/0/0/0).
  - test-quality-sentinel: has rubric (4 markers). No deficiency beyond the score.
  - design-decision-gate: no explicit self-check. Has Mandatory Stopping Criteria (L165).
- Named candidates:
  - Matt Pocock: **KEEP.** 90.7% (49/54), not underperforming. The 11-22 REDESIGN verdict is superseded. Missing self-check is a low-priority gap; no filing.
  - Impeccable: **KEEP.** 2/2, path-gated to `docs/src/**`. Insufficient data; revisit with 30-day data.
  - Design Decision Gate: **KEEP.** 30/34 (88.2%), 91 s average. Stopping criteria exist; self-check gap is low priority.
- Pattern labels: no new labels. No over-creation or under-creation evidence in this partial window. Repetition for auto-triage-issues and auditor (existing).
- Decision: **noop.** Weekly discussion is due 2026-12-06, not today. No new issue: eslint and contribution-check are covered by the 12-04 issue; visual-regression-checker and ai-moderator are with Workflow Health; the ai-moderator root cause needs logs that are integrity-filtered.

## 2026-12-04 run (issue)

## 2026-12-04 run (issue)
- Data basis: live 24h `list_workflow_runs` window, 7,250 runs. Pages 1–25 at 100/page and 51–146 at 50/page cover contiguous offsets 0–7249, so there is no gap. Outcomes: success 4241, skipped 1797, failure 518, action_required 507, cancelled 147, startup_failure 36. `list_issues` pagination is cursor-based (`after`), not `page`. The 2026-11-17 snapshot remains the last complete scored one.
- Zero or low success (executed >= 3): eslint-monster 0/22 and eslint-refiner 0/24 (workflow_dispatch, created 12-02T20:42Z; failing jobs `work_queue_prepare_persist_eslint_memory_0` and `safe_outputs`; `Run ESLint factory pre-check` on run 47320877154). pr-triage-agent 0/4 (scheduled; failing step `Execute GitHub Copilot CLI`, run 47333453516). contribution-check 0/6 (scheduled; same failing step). AI Moderator 60/73 (82.2%), Auditor 20/24 (83.3%), Avenger 17/24 (70.8%), Auto-Triage 8/13, Work Queue Stress 15/21.
- Healthy: Issue Monster 83/83, PR Sous Chef 103/104, Test Quality Sentinel 65/69, Ponytail 64/67, PR Code Quality 65/67, Agent local settings security 418/441, PR Specification Reviewer 180/203 (88.7%), Matt Pocock 58/68 (85.3%).
- Expected gating (not failures): Agentic Commands (238 action_required, command-triggered), Squad (234 action_required), Q (201 skipped), Deployment Incident Monitor (198 skipped), Agentic Workqueue (157 skipped).
- Plain CI workflows (CI, CGO, CJS, CWI, Doc Build) reported separately; not agentic.
- Tracker check: `search_issues` for eslint-refiner, pr-triage-agent, and date-bounded eslint and PR Triage queries was fully integrity-filtered (17 of 17, 30 of 30 removed). Absence is not proven. Open-issue page 1 (49 issues) has no ESLint, PR Triage, or Contribution Check tracker. #84315 is an eslint-factory rule issue, not a workflow failure.
- Root cause for the eslint pair is unverified (step logs integrity-filtered). Whether #84315 is related is unverified.
- The 12-03 decision was to file one issue. No issue number was recorded, so whether it was filed is unknown.
- Decision: this run files one issue for eslint pair, pr-triage-agent, and contribution-check (issue number not known at memory write time). The issue states the duplicate-check caveat and routes the plumbing part to Workflow Health.

## 2026-12-02 run (noop)

## 2026-12-02 run (noop)
- Data basis: `metrics/latest.json` (2026-12-02T03:02Z) is partial (4.7h, 513 executed, 87.9%). Not scored. Live `list_workflow_runs` paging covered 2,100 runs from 00:55Z to 12:52Z (about 12h of the 24h window). Page 22 returned an oversized wrapper, so the window was not extended further. Logs and safe outputs unavailable. No output sampling.
- Live ranking (agentic, executed >= 3, ~12h): issue-monster 35/35; avenger 13/13; failure-investigator 24/24; daily-trajectory-grader 24/24; ai-moderator 19/19 (37 skipped, 9 action_required, 7 cancelled); agent-local-settings-security 89/91 (97.8%); doc-build 49/50; pr-specification-reviewer 43/45 (95.6%); pr-sous-chef 36/39 (92.3%); design-decision-gate 12/13; matt-pocock 9/10; pr-code-quality-reviewer 8/10; ponytail-reviewer 8/10; test-quality-sentinel 9/12 (75.0%); visual-regression-checker 5/6; auditor 4/13 (30.8%); daily-go-test-parallelizer 0/6.
- Command-gated: agentic-commands 222/222 executed, 52 action_required (expected gating, excluded from AR).
- Plain CI, not scored as agents: CGO 10/39 (25.6%, govulncheck, tracked by #76789 per shared-alerts); CJS 27/35; CI 12/16.
- Tracker states verified with `github issue_read`: #82995 CLOSED not_planned 12-02T06:58Z; #83028 CLOSED not_planned 12-02T10:44Z; #83128 CLOSED not_planned 12-02T12:51Z (all three listed OPEN in WH 12-02). #83151 and #83181 OPEN. #81203 and #82710 (Auditor) both OPEN. #83135 OPEN.
- New observation (routed to Workflow Health, not an agent-quality finding): 13 of 37 `gh-aw work-queue` runs failed in the 12h window. 9 were `workflow_dispatch` runs on `main` at 03:28Z. Cause unverified (logs HTTP 403 DIFC). No tracker found in memory.
- Behavior patterns: none. Labels need output-count or success-rate evidence that this partial window does not provide. Auditor and DGTP are failure bursts, not over- or under-creation.
- Decision: noop. Weekly discussion due 2026-12-06. No new issue: Auditor and DGTP failures duplicate open trackers, and the work-queue burst goes to Workflow Health through shared-alerts.

## 2026-12-01 run (noop)
- Data basis: `metrics/latest.json` (2026-12-01T03:05Z) is partial. Logs hit a 60s deadline after 12 batches (237 run attempts over 5.58h, oldest 11-30T21:30Z). The API fallback is rate limited (retry-after 22m56s). Engagement and quality are unavailable. Scores use executed-run success from this partial window only. No output sampling.
- Snapshot ranking (executed >= 3): pr-code-quality-reviewer 24/25 (96.0%); test-quality-sentinel 25/25; ponytail-reviewer 22/23 (95.7%); pr-sous-chef 19/20 (95.0%); mattpocock-skills-reviewer 22/24 (91.7%); issue-monster 16/16; design-decision-gate 3/3; auto-triage-issues 7/10 (70.0%); pr-specification-reviewer 20/28 (71.4%); auditor 3/5 (60.0%); ai-moderator 1/4 (25.0%); smoke-work-queue-worker 0/3. Insufficient data (executed < 3): visual-regression-checker 0/2.
- Snapshot artifact, not regression: pr-specification-reviewer 71% here vs 144/159 (90.6%) in the 11-29 API window. The partial window undercounts.
- Resource outliers (partial tokens): ponytail-reviewer 6.86M tokens over 23 runs (about 298k per run). auto-triage-issues 1.79M over 10 runs (about 179k per run). Single runs above 2.7M: lint-monster and daily-awf-spec-compiler-surfacing.
- Root-cause check (re-verified with issue_read on 12-01): #82697 (smoke worker), #82595 and #82554 (auto-triage), #82082 and #82377 are closed not_planned about 24h after creation. This matches the `expires: 1d` auto-close, so closure is not a fix. #82671 (VRC) is open. #81203 and #82710 (Auditor) are both open and duplicate each other.
- Behavior patterns (labels from profile data only): auditor `repetition` (two open trackers for one failure: #81203, #82710). auto-triage-issues `repetition` (two trackers within 24h, #82554 and #82595, both expired). No other labels.
- Decision: noop. The weekly discussion is due 2026-12-06. No new issue: the expiry policy is already a pending maintainer decision in shared-alerts, and Auditor tracker consolidation is owned by Workflow Health.

## 2026-11-30 run (noop)
- Data basis: `metrics/latest.json` (2026-11-30T03:18Z) is partial: logs hit a 60s deadline at batch 26 (497 runs), and quality, engagement and safe-output fields are null. Scores use executed-run success rate only. No output sampling. Lifecycle snapshot partial (checkpoint 2026-11-24, deferred 2923), so it is not mixed into run counts.
- Ranking (n>=3 executed, snapshot): ai-moderator 2/14 (14.3%); auto-triage-issues 5/10; avenger 2/3; pr-specification-reviewer 30/40 (75.0%); smoke-work-queue-dispatcher 3/4; code-scanning-dispatcher 4/5; daily-go-test-parallelizer 8/9; test-quality-sentinel 32/36; smoke-work-queue-worker 11/12; pr-sous-chef 87/91 (95.6%). Top: mattpocock-skills-reviewer 29/29, auditor 20/20, issue-monster 7/7. design-decision-gate shows 0 executed and impeccable-skills-reviewer 1/1 (insufficient data).
- Snapshot artifacts, not regressions: ai-moderator (Workflow Health says no failures in the last 30 live runs); pr-specification-reviewer 75% here vs 144/159 (90.6%) in the 11-29 API window, so the partial log window undercounts; avenger 2/3 vs live about 23/24 (#82307). auto-triage-issues 5/10 is tracked by #82274 and #82325 (Workflow Health owns).
- Prompt audit: no change to the 11-29 verdicts. Matt Pocock KEEP (92.1% at 24h); Design Decision Gate KEEP (above ecosystem average; snapshot 0 executed is a gap, not a failure); Impeccable insufficient data.
- Search: `search_issues` for open pr-specification-reviewer issues returned one match, #82452. The integrity policy filtered it (lower than "approved"), so it is unreadable and unverified. No action taken.
- Decision: noop. Weekly discussion published 11-29 (next due 2026-12-06). No new issue, since every finding is a snapshot artifact or already tracked by Workflow Health.

## 2026-12-03 run (issue)
- Data basis: live 24h `list_workflow_runs` sweep (58 pages, 5,718 runs in window; success 3627, skipped 1258, failure 442, action_required 270, cancelled 89). Last complete scored snapshot remains `daily/2026-11-17.json`.
- Weekly discussion: last published 2026-11-29, so next due 2026-12-06. None due today.
- New finding: `eslint-refiner` 0/24 and `eslint-monster` 0/22, created 2026-12-02T20:42Z (workflow_dispatch, main). Failing jobs are `work_queue_prepare_persist_eslint_memory_0` and `safe_outputs`; `activation`, `agent`, `detection`, and `evals` pass. This is plumbing, not agent logic. Step error text is integrity-filtered (`resource:get_job_logs` below "approved"), so the root cause is unverified.
- New finding: `pr-triage-agent` 0/4 (scheduled, 12-03 00:47, 06:34, 12:29Z). Logs unreadable; root cause unverified.
- Untracked: neither appears in shared-alerts, workflow-health-latest, or metrics. Open-issue search is inconclusive because integrity filtering removed results.
- Prompt audit (bottom 10 by 24h success): eslint-monster 0/22, eslint-refiner 0/24, pr-triage-agent 0/4, auditor 8/24, contribution-check 2/6, daily-go-test-parallelizer 5/11, smoke-claude-dynamic 2/4, smoke-pi 2/3, auto-triage-issues 15/21, smoke-work-queue-dispatcher 3/4. Prompt deficiency for the eslint pair and pr-triage cannot be assessed until the step error is readable. The failure sits in plumbing that runs before the agent prompt.
- Named verdicts re-checked: Design Decision Gate KEEP (55/56 pooled, Mandatory Stopping Criteria at L165, evals at L126). Matt Pocock REDESIGN (56/62, 90.3%): Completion Contract L85, Success Criteria L97, Investigation Budget L107, no explicit self-check. Impeccable path-gated, insufficient data (2 runs).
- Decision: file one issue for the eslint pair and pr-triage (new, untracked, 0 successes). Duplicate search was inconclusive, so the issue says so.

## 2026-11-29 run (weekly discussion)
- Data basis: `latest.json` (2026-11-29T03:12Z) is partial for logs, but the 24h run-count window is complete: 22 workflows with executed >= 3 (879 executed, 819 successful, 93.2%). Ecosystem: 1,023 executed, 906 successful (88.6%). Compared with the 11-17 scored snapshot, which remains the last complete one.
- Bottom 10 (24h): code-scanning-dispatcher 1/6 (16.7%); daily-go-test-parallelizer 8/12 (66.7%); auto-triage-issues 10/12; contribution-check 5/6; auditor 21/24 (#81203 OPEN); ai-moderator 84/95 (88.4%, avg 227s vs `timeout-minutes: 5`); pr-specification-reviewer 144/159; design-decision-gate 39/43 (90.7%); mattpocock-skills-reviewer 35/38 (92.1%); pr-sous-chef 119/126 (94.4%).
- Prompt audit: corrects two stale notes. Matt Pocock has Success Criteria (~L103), Investigation Budget (~L113), and Completion Contract (~L85). It lacks an explicit self-check step, which is the only gap. Design Decision Gate has Mandatory Stopping Criteria (~L165) and evals (~L125). Verdict for both: KEEP. Both are above the ecosystem average, so this is not an underperformance case.
- code-scanning-dispatcher: 168 lines, no success criteria or self-check. Failures at activation/snapshot steps look like infrastructure, not prompt logic. Routed to Workflow Health; root cause unverified (logs return HTTP 403 DIFC).
- DGTP: budget and HTTP 429 failures. It already has a self-check (L116). Not a prompt-logic defect; tracked in #82039 and #82024.
- ai-moderator: avg 227s now, so the 5-minute timeout is no longer the clear cause. Earlier 860s and 1222s figures were from earlier windows.
- Tracker states verified with `github issue_read`: #81203 OPEN; #82039 OPEN; #82029 OPEN; #82024 OPEN; #82078 CLOSED 11-29 04:48Z; #81792 CLOSED 11-28.
- Decision: weekly discussion published (due 2026-11-29). No new issue: the Matt Pocock self-check gap is low priority at 92.1%, and the other findings duplicate open trackers or belong to Workflow Health. Duplicate search for Matt Pocock reviewer issues returned nothing open.

## 2026-11-28 run (noop)
- Data basis: `latest.json` and `daily/2026-11-28.json` are partial for logs (7 batches; oldest log run 2026-11-27T20:44Z), but the 24h API window is complete (39 pages). Ecosystem: 371 workflows, 253 active, overall success 85.0%. Not a trend; 11-17 remains the last complete scored snapshot.
- Bottom (n>=3 executed, 24h): auditor 16/24 (66.7%, #81203 OPEN); daily-go-test-parallelizer 8/12 (unchanged); test-quality-sentinel 22/29 (75.9%). The sentinel dip is not a main-branch regression: its 5 failures (11-27 20:00Z to 23:01Z) ran on in-flight PR branches, and the 16 runs since 11-27T23:14Z are all success. ai-moderator 67/80 (83.8%, avg 1222s vs `timeout-minutes: 5`) remains with Workflow Health.
- Top: issue-monster 91/92, avenger 24/24, pr-sous-chef 119/124 (96.0%), design-decision-gate 27/29 (93.1%).
- Stale attributions corrected: #81495 (security audit) and #81470 (model inventory) are CLOSED not_planned (2026-11-27T14:40:35Z and 12:41:45Z), not OPEN as the 11-27 shared-alerts entry states. This is the same 24h expiry-closure pattern already recommended to maintainers (2026-09-21, 2026-11-14). #81538 CLOSED completed; #81455 CLOSED not_planned; #81440, #81203, #80251 OPEN (verified via `github issue_read`).
- Decision: noop. The weekly discussion is due 2026-11-29 (Sunday), so it is not due today. No new issue, since every finding duplicates an open item or is already on record.

## 2026-11-27 run (noop)
- Data basis: `daily/2026-11-27.json` is partial (logs stop at 2026-11-26T21:15Z; safe-output and engagement null), but run counts are complete for the 24h API window: 1095 executed, 950 successful (86.8%), 371 workflows. Not scored as a trend; 11-17 remains the last complete scored snapshot.
- Bottom (n>=3 executed, 24h): smoke-work-queue-dispatcher 2/4 (#81440 OPEN); auto-triage-issues 4/8 (down from 14/18 on 11-26; #81455 CLOSED not_planned 2026-11-27T10:40Z, created 11-26T21:26Z, i.e. ~13h, shorter than the 24h `expires: 1d` pattern on record; the closure mechanism is unverified); daily-go-test-parallelizer 8/12 (unchanged); auditor 17/24 (#81203 OPEN); visual-regression-checker 3/4; contribution-check 5/6; smoke-work-queue-worker 10/12.
- Ai-moderator 87/100 executed, avg 860s vs `timeout-minutes: 5` in source. Earlier note cited 10,603s avg; the metric moved. Timeout cause still unverified; route to Workflow Health.
- Top: issue-monster 92/92, code-scanning-dispatcher 6/6 (WH confirms recovery), aw-failure-investigator 48/48, code-scanning-fixer-worker 18/18.
- Redesign verdicts unchanged: Matt Pocock 41/45 (91.1%), no self-check or rubric. Design Decision Gate 44/45 KEEP. Impeccable insufficient data.
- Tracker states verified with `github issue_read` (state fields only): #81455 CLOSED not_planned; #81440, #81203, #80251, #81495 OPEN.
- Decision: noop. Weekly discussion filed 2026-11-22, next due 2026-11-29. The auto-triage and smoke-dispatcher failures are already tracked by WH. The expiry-closure recommendation (2026-09-21, 2026-11-14) still covers the premature closures, so no new issue.

## 2026-11-26 run (noop)
- Data basis: `daily/2026-11-26.json` is partial for logs (7 batches, 21:13Z to 02:52Z) but complete for the 24h API window (34 pages, 928 executed, 774 succeeded, 83.4%). The 11-17 snapshot remains the last complete scored one, so these counts are not compared as a trend.
- Bottom of ranking (n>=3 executed, 24h): code-scanning-dispatcher 0/6 (tracked in shared-alerts, Workflow Health owns it); daily-go-test-parallelizer 8/12; visual-regression-checker 2/3; ai-moderator 35/47; smoke-work-queue-dispatcher 3/4; auto-triage-issues 14/18; auditor 19/24; design-decision-gate 31/37 (83.8%).
- Redesign candidates: Matt Pocock 28/29 (24h), 9/10 on 11-25, so recent success is no longer the weak signal. REDESIGN verdict stays on prompt grounds (no self-check or rubric), not metrics. Impeccable 0 runs is expected: the trigger is path-gated to `docs/src/**`. KEEP, insufficient data. Design Decision Gate KEEP. Failure burst continues (runs 45520576298, 45481002959), already tracked.
- Decision: noop. Weekly discussion filed 2026-11-22, next due 2026-11-29. No new issue, since every finding duplicates an open item.

## 2026-11-24 run (noop)
- Data basis: unchanged. `latest.json` and `daily/2026-11-23.json` are partial (2.9h, 40 runs, 34 executed, 26.5% success). Not scored. Last complete snapshot is still `daily/2026-11-17.json`.
- Partial snapshot conflicts with live data. pr-sous-chef shows 1/10 in the partial snapshot, but the last 100 live runs (2026-11-23 to 11-24) are all `success` (38 on 11-23, 62 on 11-24). Treat the partial 26.5% rate as a collector artifact, not a regression.
- Squad (18) and Agentic Commands (18) `action_required` are all `pull_request_review_comment` events from the Copilot actor. Squad run 45390305644 has 0 jobs, so these are approval/command gating, not agent failures. Excluded from AR.
- Decision: noop. Weekly discussion filed 2026-11-22; next due 2026-11-29. No new issue, since open items are already on record.

## 2026-11-23 run (noop)
- Data basis: unchanged. Last complete scored snapshot is `metrics/daily/2026-11-17.json`. `metrics/daily/2026-11-23.json` is partial (2.9h coverage, 2026-11-22T02:41Z to 2026-11-23T02:49Z; log collection hit the 60s deadline after 40 runs). `daily/2026-11-22.json` and `latest.json` are also partial and not scored.
- No new verified finding. Weekly discussion was filed 2026-11-22 and the next is due 2026-11-29, so none is due today.
- Decision: noop. No new issue or discussion, since the open items (expires:1d maintainer decision, DGTP budget, ai-moderator timeout) are already on record.

## 2026-11-21 run (noop)
- Data basis: unchanged. Last complete scored snapshot is `metrics/daily/2026-11-17.json` (368 workflows, 618 executed, 78.0% success, 195 primary outputs, 88.35M tokens). 11-18, 11-19, 11-20 and `latest.json` (window 11-19 to 11-20) are partial and not scored.
- New verified finding: `pr-sous-chef` (lock file `pr-sous-chef.lock.yml`) had 57 failures out of 123 live runs in the 2026-11-19T02:57Z to 2026-11-20T02:37Z window. Since 2026-11-20T17:47Z, 99 of 100 live runs succeeded. The partial 11-20 snapshot (43 failures) undercounts the live data. This is an operational burst that has recovered, so it is routed to Workflow Health, not scored as a quality decline.
- Fix trackers closed `not_planned` exactly 24h after creation: #79421 (maintenance for `expires: 1d`, created 11-20T04:40Z, closed 11-21T04:40Z) and #79418 (Auditor P1, same timing). The expiry problem also blocks its own fix tracker. Recommendation carried into the 11-22 weekly report, not refiled.
- Decision: noop. Weekly discussion is due 2026-11-22. No new issue, since the expiry recommendation is already on record and a new filing would duplicate it.

## 2026-11-20 run (noop)
- Data basis: last complete scored snapshot is `metrics/daily/2026-11-17.json` (368 workflows, 618 executed, 78.0% success, 195 primary outputs, 88.35M tokens; re-verified). 11-18, 11-19, 11-20 snapshots and `latest.json` are partial and not scored.
- Tracker states re-verified via `github issue_read` (state fields only): #78066 CLOSED not_planned, closed_at 2026-11-17T14:40:35Z (created 11-15T12:53Z; ~2d, matches `expires: 2d`). Correction: earlier notes give 12:53Z as the close time; 12:53Z is the expiry time. #77984 CLOSED not_planned 11-16T04:48Z. #78921, #78922, #78923 CLOSED not_planned 11-19T04:40Z (created 11-18T04:39Z, ~24h, matches `expires: 1d`). #78259, #78416, #78418, #78429 CLOSED not_planned 11-17 (created 11-16). No open tracker is verifiable: open-issue list fully integrity-filtered (30 of 30 hidden).
- Likely self-filed: #78066 carries the `cookie` label and a 2d expiry, and the 11-15 run logged 2 issues. Inferred, not verified via author. If so, this workflow's own `expires: 2d` also auto-closes its trackers while failures persist.
- Inconsistency confirmed for mattpocock-skills-reviewer, comments_added by complete day: 11-13 0, 11-14 0, 11-15 39, 11-17 0 (11-16 partial 49). Exec 19/32/52/33.
- Decision: noop. The expiry-closure recommendation (2026-09-21, 2026-11-14, 2026-11-17) already covers this. Filing a new issue would duplicate it. Next weekly discussion due 2026-11-22.

Data basis: `metrics/latest.json` (collection_status complete; window 2026-11-16T02:33Z to 2026-11-17T02:33Z). Quality and engagement fields are null, so scores use executed-run success rate only. No output sampling was done.
Totals (11-17): 618 executed, 78.0% successful, 88.3M tokens, 195 safe outputs.
Daily overall rate: 11-13 55.3%, 11-14 72.4%, 11-15 77.4%, 11-16 77.4% (partial), 11-17 78.0%.

## Ranking (complete 11-17, executed >= 3; cmd = command-triggered, rate on executed runs)
Top: issue-monster 70/70 (100%); ponytail-reviewer 35/37 (94.6%, cmd, 8.46M tokens); pr-sous-chef 77/83 (92.8%, cmd, 18 issues and 21 comments); test-quality-sentinel 38/41 (92.7%); pr-code-quality-reviewer 30/33 (90.9%); design-decision-gate 13/15 (86.7%, cmd, 0.16M tokens).
Middle: contribution-check 5/6 (83.3%, 5 issues created); auto-triage-issues 4/6 (66.7%, 1.28M tokens); mattpocock-skills-reviewer 25/33 (75.8%, cmd, 2.72M tokens); pr-specification-reviewer 27/36 (75.0%, cmd, avg 4170s).
Bottom: auditor 12/19 (63.2%); ai-moderator 5/17 (29.4%, avg 10603s); daily-go-test-parallelizer 0/8 (0%, 7.63M tokens); dependabot-burner 0/3 (cmd, 2.40M tokens).
Small samples (<3 executed): impeccable-skills-reviewer 2/2; visual-regression-checker 1/2; ab-testing-advisor 0/1 (7.41M tokens); audit-workflows 0/1 (7.32M tokens).

## Trend notes
- auditor: 0/21 (11-15), 2/21 (11-14), 12/19 (11-17). Partial recovery. Workflow Health reports 7 consecutive live failures at "Collect failure evidence" since 11-16T21:28Z.
- ai-moderator: 9/16 (11-13), 12/18 (11-14), 2/10 (11-15), 5/17 (11-17). Not stable.
- daily-go-test-parallelizer: 0/8 (11-17). Failures are agent-declared budget-limited incompletes (Workflow Health). Parent #77069 closed not_planned.
- mattpocock-skills-reviewer comments: 0 (11-13), 0 (11-14), 39 (11-15), 49 (11-16 partial), 0 (11-17). Output volume is inconsistent.

## Bottom-10 prompt audit (grep markers: self-check, rubric, success-criteria, examples)
1. daily-go-test-parallelizer (133 lines; 2 self-check, 0 rubric, 0 criteria). The earlier "contradictory tool guidance" finding is STALE. The prompt now permits `go test` validation and forbids pre-screening. Remaining deficiency: budget and turn limits produce incompletes, and the prompt sets no success criteria.
2. auditor (851 lines; 1 self-check, 0 rubric, 1 criteria). Logs return HTTP 403 (difc_forbidden), so the prompt deficiency is NOT established. Tracker #78066 is OPEN (verified 11-17).
3. ai-moderator (315 lines; 1 self-check, 1 rubric, 0 criteria). `timeout-minutes: 5` against a 10,603s average may be queue time in the metric. Unverified. Route to Workflow Health; not a prompt finding.
4. dependabot-burner (582 lines; 0 self-check, 0 rubric, 0 criteria, cmd). 0/3. Route to Workflow Health.
5. mattpocock-skills-reviewer (326 lines; 0 self-check, 0 rubric, 1 criteria, 4 examples, cmd). Missing self-assessment loop. Verdict: REDESIGN.
6. pr-specification-reviewer (326 lines; 0 self-check, 0 rubric, 1 example, cmd). Failures trace to the non-agent push_ledger_changes job (#77383 closed completed 11-14). Not a prompt issue.
7. pr-sous-chef (393 lines; 0 self-check, 0 criteria, cmd). Missing self-assessment loop. Watch item; no baseline for over-creation.
8. contribution-check (339 lines; 0 self-check, 0 criteria, 5 examples). 1 failed run of 6. Earlier "bad labels" alert (lgtm/needs-work) is STALE: get_label returned both names. Failure cause otherwise unverified. Sample too small.
9. auto-triage-issues (392 lines; 0 self-check, 0 criteria, 2 examples). 2 failed runs of 6. Sample too small.
10. visual-regression-checker (116 lines; 0 self-check, 0 rubric, 0 criteria). 1/2 executed. Missing success criteria, self-assessment loop, and rubric. Sample too small to act on.

## Named reviewer verdicts
- Matt Pocock Skills Reviewer: REDESIGN (unchanged). 75.8% success; comment-volume swings; no self-check or rubric.
- Design Decision Gate: KEEP. 13/15 (86.7%), 0.16M tokens (~10K/run). Earlier "trim tokens" note is not supported; drop it.
- Impeccable Skills Reviewer: KEEP. 2/2 (100%). Insufficient data.

## Pattern labels (count-only rule; a quiet agent can be correct)
- under-creation (>= 3 executed, 0 primary safe outputs in the 11-17 window): auditor (12 successful, 0 outputs), daily-go-test-parallelizer (0 successful, 0 outputs). Confirm intent before acting.
- under-creation candidates (0 outputs of every type in the 11-17 window; small samples): test-quality-sentinel (38/41; zero in 5 of 6 complete snapshots since 11-03), code-scanning-fixer (4/5), aw-failure-investigator (4/4). A quiet agent can be correct. Confirm intent before acting.
- ai-moderator removed from under-creation: 11-17 by-type shows 4 add_labels (0 primary outputs; labels are not counted as primary).
- inconsistency: mattpocock-skills-reviewer (see trend notes).
- over-creation, repetition, scope-creep: none flagged from profile data.

## Resource outliers (11-17 tokens)
ponytail-reviewer 8.46M (37 runs, ~229K/run); daily-go-test-parallelizer 7.63M (0 successful); ab-testing-advisor 7.41M (1 run, failed); audit-workflows 7.32M (1 run, failed); mattpocock-skills-reviewer 2.72M (33 runs); dependabot-burner 2.40M (0/3).

## Verified this run (2026-11-17, via github issue_read)
- #78066 (Auditor) OPEN, created 2026-11-15T12:53Z.
- #78259 (AI Moderator) CLOSED not_planned: created 11-16T04:51Z, closed 11-17T04:58Z. Workflow Health's 11-17 note still lists it as open; that note is stale.
- #78416 (Dependabot Burner) CLOSED not_planned: created 11-16T16:14Z, closed 11-17T04:40Z.
- #78418 (Avenger) CLOSED not_planned: created 11-16T16:29Z, closed 11-17T04:40Z. Workflow Health's note still lists it as open; stale.
- #78429 (Auto-Triage Issues) CLOSED not_planned: created 11-16T18:25Z, closed 11-17T06:44Z.
- #77062 CLOSED not_planned: created 11-12T04:37Z, closed 11-13T04:40Z (~24h).
- #77641 CLOSED not_planned: created 11-14T04:38Z, closed 11-15T04:40Z (~24h).
- #77069 CLOSED not_planned (DGTP parent, 11-14). #77383 CLOSED completed (11-14). #77984 CLOSED not_planned (11-16; earlier notes calling it open are stale; pattern not re-verified).
- Pattern: WH-filed trackers close not_planned 12-24h after creation while their workflows still fail. Matches `expires: 1d` (group: true) in workflow-health-manager.md, lines 27-29. The 2026-09-21 and 2026-11-14 recommendations still apply.
- Search results are integrity-filtered (5 to 10 items removed per query). Duplicate checks are unreliable.
- metrics-collector.md still has no model-provider under engine (codex, model copilot/gpt-6-luna). Whether this is required is unverified. Its 0 runs are likely window artifacts.

## Decision this run
Weekly report already published 11-15; next weekly due 11-22. No new discussion or issue: the expiry-closure pattern is already recommended to maintainers (2026-09-21, 2026-11-14), and a new filing would duplicate. Terminal output: noop.

## Run log (condensed)
- 2026-11-11: ranking from 11-08 snapshot.
- 2026-11-12: full ranking, Pocock/Impeccable/DDG verdicts.
- 2026-11-14: ranking from complete latest.json. pr-spec attributed to downstream ledger job.
- 2026-11-15: full ranking, bottom-10 audit, weekly discussion, 2 issues.
- 2026-11-16: ranking from complete 11-15 snapshot. Verified trackers. Corrected aw_cj01, DDG tokens, and labels. noop.
- 2026-11-17: ranking from complete 11-17 snapshot. Verified trackers via github issue_read. Corrected DGTP prompt note. Recorded expiry-closure pattern. noop.
- 2026-11-18: re-verified 11-17 complete snapshot (618 executed, 482 successful, 88.35M tokens, 195 primary outputs; all match). 11-18 snapshot partial (2.25h window), not scored. Corrected ai-moderator under-creation; added zero-output candidates. noop.
- 2026-11-20: 11-17 snapshot re-verified; 9 tracker states re-verified; #78066 closed_at corrected; mattpocock inconsistency confirmed over 5 complete/partial days. noop.

## 2026-11-22 run (weekly report filed)
- Data basis: last complete snapshot `metrics/daily/2026-11-17.json` (368 workflows, 618 executed, 78.0% success). 11-18 to 11-22 and `latest.json` are partial and unscored.
- Report: weekly performance discussion filed (so_ubSVMTvIQ-q8). Includes rankings, bottom-10 prompt audit, named verdicts (Matt Pocock REDESIGN, Impeccable KEEP, Design Decision Gate KEEP), pattern labels, and maintainer decisions.
- Verified: #79421 and #79418 closed not_planned at 24h (expires:1d pattern). #79686 closed completed while failures continue.
- Open: expires:1d maintainer decision; ai-moderator timeout (5 min vs 10,603s average) unverified as queue time; DGTP 25-credit and 60-turn budget decision.
