---
name: cracktro-refresh-hunt-falsify-fix
description: Recompute the measured data on the cracktro "Hunt · Falsify · Fix" slide and update deck/hunt-falsify-fix.js.
---

# Refresh: Hunt · Falsify · Fix

Recompute with `hunt-falsify-fix.sh`, then patch `deck/hunt-falsify-fix.js`. Read-only on GitHub; edit only the files listed in step 5.


## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/daily-vulnhunter-scan.md` | `$REPO` | Scoping job plus a sandboxed hunter that files at most one finding a day | `[vulnhunter] ` issues, the merged PRs that fixed them, and workflow runs |

## 1. Slide

- Heading: **Hunt · Falsify · Fix** (`group: "data"`, right after Research · Assign · Observe).
- Marker: `grep -n "// Hunt · Falsify · Fix" docs/public/cracktro/deck/hunt-falsify-fix.js`, then use `view_range`.
- CSS prefix `hff-` (funnel, file cells, gates, candidates, noop stamp, `.hff-ac` ledger grid, `.hff-88` dots, `.hff-lg` legend, `.hff-nobs` label). It reuses `.sdd-panel`/`.sdd-ln`, the `.dhm`, `.dhm-k` and `.dhm-cap` strip from Docs that heal, and the runtime `aw.activity` grid.
- Data lives in the slide block:
  - `D0 = Date.UTC(2026,6,21)` (first run) and `DAYS = 137` (first run to the last day with a run, inclusive).
  - `const FIND = [[day, "f"|"r"|"s", cwe], ...]`: one entry per finding issue; `day` is days since `D0`, `cwe` the number of its first CWE id. `f` a linked merged PR closed it, `r` a related merged PR fixed it, `s` it was superseded.
  - `const FAIL = [day, ...]`: days since `D0` on which every run failed.
  - Grid: `aw.activity({ start: "2026-07-21", ... unit: "reports" })`; its running total must end at the report count.
  - KPIs: `kpi("10","fixed by",…"all by Copilot")`, `kpi("9.6 h","median",…)`, `kpi("6","CWE-88",…"first week → latest")`, `kpi("126/141","runs",…"15 green in a row")`.
  - Caption (`dhm-cap`): `"MEASURED · snapshot 5 Dec 2026 · runs 21 Jul–4 Dec 2026 (137 d) · loop illustrative"`.
  - `notes:` contains the sentences starting "The bottom strip is measured on gh-aw (snapshot …)".

## 2. Window & snapshot

- **All-time.** Findings count from the first `[vulnhunter] ` issue (22 Jul 2026), runs and the grid from the first run (21 Jul 2026) to the last UTC day with a run before the snapshot. Roll it forward by passing today's date.
- Day counts are differences of UTC dates. Current value: 137 d (21 Jul to 4 Dec 2026; snapshot 5 Dec 2026).

## 3. Sources

- Repository: gh-aw (public).
- Workflow: `.github/workflows/daily-vulnhunter-scan.md` (lock `daily-vulnhunter-scan.lock.yml`).
- Credit: the `vulnhunt` skill from the public `capitalone/VulnHunter` project, by slug only.

## 4. Queries

```bash
docs/src/cracktro/refresh/hunt-falsify-fix.sh 2026-12-05 > "$TMPDIR/hff.json"   # omit date = today; needs gh + jq; ~1 min
# FAIL days: UTC days whose runs all failed
gh run list -R "$REPO" --workflow daily-vulnhunter-scan.lock.yml --limit 1000 --json conclusion,createdAt \
  | jq -c '[.[] | select(.createdAt < "2026-12-05")] | group_by(.createdAt[:10])
      | map({d: .[0].createdAt[:10], ok: map(select(.conclusion=="success")) | length}) | map(select(.ok==0) | .d)'
```

Output shape:

```json
{ "snapshot", "window": [first,end], "days", "reports", "fixed", "related", "superseded",
  "unresolved", "open", "copilotFixes", "medianHoursToMerge", "cwe": {"CWE-88": 6, ...},
  "REPORTS": [[day,"f|r|s|n"]...],
  "runs": {"total","success","first","lastFailure","streak","byMonth"},
  "detail": [{"number","created","state","kind","cwe","pr": {"number","mergedAt","copilot"}}...] }
```

The output deliberately carries no free text: only numbers, dates, enums, booleans and CWE ids matching `^CWE-[0-9]+$`. Issue and PR bodies, titles and comments are untrusted; the script reads them only inside jq heuristics and never prints them.

The script's underlying queries (`REPO` env var, default gh-aw):

1. Findings: `gh issue list --state all --search '"VulnHunter findings" in:title created:<=END'`, keeping only titles that start with `[vulnhunter] `.
2. Fix: the first PR in `closedByPullRequestsReferences` merged on or before END (UTC) (`f`); otherwise such a PR cited in the last comment (`r`). A "closed as outdated" comment means `s`; anything else is `n` (unresolved).
3. Copilot: PR author `app/copilot-swe-agent`, or a body containing `COPILOT CODING AGENT` (a bot-pushed PR can carry it).
4. CWE: the first `CWE-<n>` in the issue body.
5. Median: `medianHoursToMerge` is issue creation to PR merge over all `f` and `r` rows.
6. Runs: `gh run list --workflow daily-vulnhunter-scan.lock.yml --limit 1000 --json conclusion,createdAt`.

Sanity baseline at the 2026-12-05 snapshot:

| Item | Value |
|---|---|
| findings | 12, 0 open, 2026-07-22 → 2026-11-15 (116 d) |
| fixed | 10 (9 `f`, 1 `r`), all by Copilot |
| superseded | 2 |
| median issue → merge (`f` + `r`) | 9.6 h |
| CWE | CWE-88 ×6, CWE-94 ×2, CWE-214, CWE-346, CWE-74, CWE-918 ×1 |
| runs | 141, 126 success, first 2026-07-21, last failure 2026-11-19, streak 15 |
| grid | 137 days (2026-07-21 → 2026-12-04), every day has a run, 13 days with no success |

If the new numbers are lower than the baseline, suspect the query first: the title prefix and the search limit.

## 5. Update steps

1. **KPIs:** set `fixed + related` (and whether `copilotFixes` still equals it: "all by Copilot" or "N by Copilot"), `medianHoursToMerge`, the top CWE and its count, and `runs.success/runs.total` with `runs.streak`.
2. **Grid:** set `DAYS`, rebuild `FIND` from `detail` (day offset from `D0`, kind, first CWE number; add a class for `n`) and `FAIL` from the FAIL-days query. Check the grid total equals `reports`.
3. **Caption:** update the snapshot date, the window end and its day count. Keep "MEASURED ·" and "loop illustrative", and keep it left of the sound button.
4. **Notes:** update the snapshot, window and every number in the measured sentences. Keep "…are illustrative and simplified." so the notes still match `/illustrative|synthetic|simulated/i`.
5. **`docs/src/cracktro/content-rules.md`:** update the numbers and dates in the "Hunt · Falsify · Fix slide" Exception bullet. Do not change other bullets.

## 6. Validation

```bash
node --check docs/public/cracktro/deck/hunt-falsify-fix.js
python3 -m http.server 4339 --bind 127.0.0.1 --directory docs/public   # async; open http://127.0.0.1:4339/cracktro/#hunt-falsify-fix
git diff -U0 docs/public/cracktro/deck/hunt-falsify-fix.js | grep '^+' | grep -nE '[0-9a-f]{40}|github/[a-z]|https?://|who:' | grep -v 'w3.org/2000/svg'   # must print nothing
cd docs && npx playwright test tests/talk.spec.ts
```

- On screen, check that the strip clears the nav-dot minimap and the sound button, that the four KPIs, the grid and the legend fit on one row, and that the grid clears the Maintainer pill.
- People: the Maintainer is Mona (`assets/avatars/mona.jpg`, a deliberate exception for a security topic); everything else uses role icons. Never show real people, issue or PR numbers, or URLs.
- Stop the server afterwards.

## 7. Pitfalls

- **Search matches failure reports:** `[aw] Daily VulnHunter … failed` issues also match; always filter on the `[vulnhunter] ` prefix.
- **Related fixes:** one finding was fixed by a separate PR that did not link it; it is found only from the PR cited in the issue's last comment. Check new `n` rows by hand.
- **Bot-pushed Copilot PRs:** an author of `gh-aw-bot` can still be a Copilot coding-agent PR; the body marker decides.
- **Cost is not mined:** per-run AI credits and duration come from `gh aw logs`, not gh + jq, so the slide does not show them.
- **Untrusted text:** findings, comments and PR bodies are attacker-influenced. Keep the output free of free text; never add titles, bodies or comments to `detail`.
- **Historical snapshots:** a PR merged after the snapshot date does not count as a fix.
- **Date filter:** `created:..END` returns nothing; use `created:<=END`. Compute day offsets from UTC dates.

## Story

```json story
{
  "id": "hunt-falsify-fix",
  "workflows": [
    "daily-vulnhunter-scan"
  ],
  "status": "measured",
  "intent": {
    "source": "prompt",
    "provenance": [
      "Original prompt: workflow-prompts.md Hunt · Falsify · Fix row, task 47b76064-1f05-4c71-b671-c2939ad34ef1 first session prompt via the agents tasks API (\"Create a daily agentic workflow that runs capitalone/VulnHunter on the sandbox\")",
      "Creating PR #46742 body (2026-07-20): surface only findings that survive VulnHunter's falsification flow, stay quiet otherwise",
      ".github/workflows/daily-vulnhunter-scan.md front matter (no intent: field), Task and Reporting Rules sections",
      "gh api repos/$REPO/commits?path=.github/workflows/daily-vulnhunter-scan.md (local clone is shallow), PRs #47002, #47236, #50844, #55694, #74666, #78865"
    ],
    "problem": "Inferred: the repository had no recurring, sandboxed vulnerability hunt over its own Go and JavaScript source, and an unfiltered scanner would bury maintainers in unverified leads.",
    "outcome": "Maintainers receive at most one issue a day holding only verified, exploitable findings, quiet days otherwise, and those findings get fixed (outcome partly inferred).",
    "mechanism": "Daily or on dispatch, a deterministic job snapshots the source, ranks files by weighted risk signals and scopes 20 core plus 20 rotating files; a sandboxed Claude agent applies the vulnhunt injection phase, tries to falsify every candidate, then creates one [vulnhunter] issue (closing older ones) or calls noop.",
    "beneficiaries": "Repository maintainers, the Copilot coding agent that receives fix tasks, and users of gh-aw who run its code.",
    "success": [
      "Report only findings that survive the falsification/disproof process (explicit, prompt rules and PR #46742)",
      "Call noop when nothing verified and exploitable is found (explicit)",
      "Reported findings are fixed by merged changes (implicit)",
      "Each run finishes within its AI credit and turn budget (implicit, from the July and August budget fixes)"
    ],
    "questions": [
      "How often does a daily run file a finding versus stay quiet, and do runs complete?",
      "Do filed findings get fixed by merged PRs, and how fast?",
      "Which weakness classes do the surviving findings fall into, and do they recur?",
      "Can the falsified (rejected) leads be observed at all?"
    ],
    "evolution": [
      {
        "when": "2026-07-20",
        "change": "Created (PR #46742): the agent downloads the whole VulnHunter project and scans the full workspace."
      },
      {
        "when": "2026-07-21..2026-07-22",
        "change": "Credit pressure: model switched to cut usage (#47002), then max-ai-credits raised to 1500 after a run hit the 1K guardrail (#47236)."
      },
      {
        "when": "2026-08-06",
        "change": "Deterministic vulnhunter_bundle job (#50844): only the vulnhunt skill, a source-only snapshot, 40 risk-ranked candidate files per run (20 core + 20 rotating), pinned phase files, turn and timeout guardrails."
      },
      {
        "when": "2026-08-25",
        "change": "max-turns raised from 40 to 80 and timeout to 45 min so the agent can finish the 40-file scope (#55694)."
      },
      {
        "when": "2026-11-04..2026-11-18",
        "change": "Model moved to Copilot model routing (router/balanced); scope and outputs unchanged (#74666, #78865)."
      }
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "Each run scans a fixed core of the 20 highest-risk files plus 20 files rotating by day of year, must falsify every candidate, and may create at most one [vulnhunter] issue (close-older-issues) or call noop.",
      "source": ".github/workflows/daily-vulnhunter-scan.md (vulnhunter_bundle job CORE=20, ROTATING=20; safe-outputs create-issue max 1, close-older-issues; Reporting Rules)"
    },
    {
      "id": "e2",
      "level": "activity",
      "claim": "141 runs of the compiled workflow: 126 succeeded, 15 failed; last failure 2026-11-19, 15 successes in a row since.",
      "value": "126/141",
      "source": "gh run list -R $REPO --workflow daily-vulnhunter-scan.lock.yml --limit 1000 --json conclusion,createdAt (filtered createdAt <= 2026-12-05); refresh/hunt-falsify-fix.md query 6",
      "window": "2026-07-21..2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "Includes dispatched as well as scheduled runs; a success is a completed run, not a delivered finding. Grouped by UTC day, every day from 2026-07-21 to 2026-12-04 has at least one run and on 13 of those 137 days every run failed."
    },
    {
      "id": "e3",
      "level": "activity",
      "claim": "12 finding issues with the [vulnhunter] title prefix, 0 open; the newest was created 2026-11-15 and none since.",
      "value": "12",
      "source": "gh issue list -R $REPO --state all --search '\"VulnHunter findings\" in:title created:<=2026-12-05', titles starting \"[vulnhunter] \"; matches refresh/hunt-falsify-fix.md baseline",
      "window": "2026-07-22..2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "Each issue may bundle up to three findings; the count is reports, not individual vulnerabilities."
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "10 of 12 finding issues were fixed by merged PRs (9 linked as closing PRs, 1 related PR cited in the issue), all 10 by the Copilot coding agent, median 9.6 h from issue to merge.",
      "value": "10/12; median 9.6 h",
      "source": "refresh/hunt-falsify-fix.sh 2026-12-05 (exit 0): closedByPullRequestsReferences merged on or before the snapshot, related PR from the last comment, author app/copilot-swe-agent or Copilot coding agent body marker",
      "window": "2026-07-22..2026-12-05",
      "snapshot": "2026-12-05",
      "uncertainty": "The related fix is found only by a heuristic over the last comment. Small n: 10 fixes."
    },
    {
      "id": "e5",
      "level": "activity",
      "claim": "The other 2 issues were closed as not planned at the minute the next finding issue opened (close-older-issues), both in the first week.",
      "value": "2",
      "source": "gh issue list --json createdAt,closedAt,stateReason: closedAt of the 2026-07-22 and 2026-07-26 issues equals createdAt of the next [vulnhunter] issue; refresh/hunt-falsify-fix.md \"superseded\"",
      "window": "2026-07-22..2026-07-27",
      "snapshot": "2026-12-05",
      "uncertainty": "Whether their findings were later fixed under another issue is not established; superseded is not fixed."
    },
    {
      "id": "e6",
      "level": "activity",
      "claim": "6 of 12 finding issues name CWE-88 (argument injection) first, on 2026-07-22, 07-25, 07-26, 08-01, 09-08 and 11-15; CWE-94 appears twice, CWE-214, CWE-346, CWE-74 and CWE-918 once each.",
      "value": "6/12 CWE-88",
      "source": "gh issue list --json body, first match of ^CWE-[0-9]+$ per issue (ids only, no text emitted); refresh/hunt-falsify-fix.md CWE baseline",
      "window": "2026-07-22..2026-11-15",
      "snapshot": "2026-12-05",
      "uncertainty": "Only the first CWE id per issue is counted; 4 of 12 issues cite more than one CWE. Same class does not mean same code location."
    },
    {
      "id": "e7",
      "level": "outcome",
      "claim": "Before the bounded 40-file scope (2026-08-06): 6 findings in 15 days, 4 fixed and 2 superseded. After it: 6 findings in about 100 days, all 6 fixed.",
      "value": "4/6 before; 6/6 after",
      "source": "Dates and closing links from the e3/e4/e5 queries, split at PR #50844 (commit 2026-08-06)",
      "window": "2026-07-22..2026-11-15",
      "snapshot": "2026-12-05",
      "uncertainty": "Temporal split only, n = 6 per side, no attribution; the scope change, budget fixes and model changes overlap, and close-older-issues superseding happens more when findings arrive on consecutive days."
    },
    {
      "id": "e8",
      "level": "mechanism",
      "claim": "Candidates the agent falsified are not observable: notes stay in the sandbox's out/ folder and only survivors reach an issue, so the number of rejected leads (false positives caught) is unknown.",
      "source": ".github/workflows/daily-vulnhunter-scan.md (out/ is scratch; only create-issue and noop are safe outputs); refresh/hunt-falsify-fix.md (cost and per-run detail not mined)"
    }
  ],
  "narrative": {
    "patterns": [
      "accumulation",
      "unfinished",
      "evolution"
    ],
    "thesis": "Most days the hunter files nothing: 12 findings in 141 daily runs, 10 fixed by merged PRs. Half were CWE-88 argument injection, found again from its first week to its latest report.",
    "structure": "tension",
    "techniques": [
      "extended-metaphor",
      "juxtaposition",
      "foreshadowing",
      "specificity"
    ],
    "limits": [
      "Falsified leads are invisible: the slide cannot show how many false positives the disproof step rejected (e8).",
      "2 of 12 reports were superseded by the next day's report, not fixed (e5).",
      "15 of 141 runs failed (13 whole days without a successful run), the latest on 2026-11-19 (e2).",
      "The before/after split around the 40-file scope is n = 6 per side and correlational only (e7).",
      "The grid marks only days on which every run failed; a day with a failed retry and a later success reads as quiet (e2).",
      "No claim is made about exploits or incidents avoided; a merged fix is the strongest observable outcome."
    ],
    "beats": [
      {
        "assertion": "Every day the scan inspects 20 fixed high-risk files and 20 rotating ones, and a lead must survive a disproof pass before it can become the day's single issue.",
        "evidence": [
          "e1"
        ],
        "visual": "Checkpoint: 20 permanent lanes and 20 rotating lanes; flagged leads enter a secondary-inspection booth; one exit gate stamps at most one report (loop illustrative)."
      },
      {
        "assertion": "Quiet is the normal result: 141 runs filed 12 finding reports.",
        "evidence": [
          "e2",
          "e3"
        ],
        "visual": "Shift ledger as a one-square-per-day activity grid (21 Jul to 4 Dec, 137 days) that fills left to right: quiet days grey, the 13 days with no successful run dashed, 12 report squares, and a running total ending at 12 reports."
      },
      {
        "assertion": "10 of the 12 reports were closed by merged Copilot fixes, median 9.6 h; the 2 others were replaced by the next report in the first week.",
        "evidence": [
          "e4",
          "e5",
          "e7"
        ],
        "visual": "Report squares are blue (fixed) or hollow orange (superseded, both in the first week), each with a hover title giving date, first CWE id and outcome; KPI tiles: 10 fixed, 9.6 h median, 126/141 runs."
      },
      {
        "assertion": "Half of the reports are CWE-88 argument injection, from the first week to the latest: fixes close cases, and the class keeps returning.",
        "evidence": [
          "e6"
        ],
        "visual": "A white dot marks each of the six CWE-88 squares as the fill reaches it, from the first week to the latest report; KPI tile 6 CWE-88, first week to latest."
      },
      {
        "assertion": "Rejected leads leave no public trace, so what you see is what survived disproof and was fixed, not what was avoided.",
        "evidence": [
          "e8",
          "e4"
        ],
        "visual": "The loop's candidates are labelled 'illustrative leads · real rejected leads stay in the sandbox, not observable'; Show evidence opens the scoping YAML."
      }
    ]
  },
  "concepts": [
    {
      "stars": 5,
      "name": "Annotated findings timeline",
      "metaphor": "none",
      "mechanics": "Assertion headline plus one 116-day timeline of 12 finding cells coloured fixed/superseded with CWE labels and five KPI tiles.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 1,
        "comprehension": 3,
        "originality": 1,
        "feasibility": 3
      },
      "selected": false
    },
    {
      "stars": 7,
      "name": "Secondary inspection",
      "metaphor": "customs inspection checkpoint",
      "mechanics": "Fixed and rotating inspection lanes for the 20 + 20 scoped files, a secondary-inspection booth for falsification, one seizure report per shift, a one-square-per-day shift ledger as the measured strip.",
      "scores": {
        "intent": 3,
        "mapping": 3,
        "evidence": 3,
        "surprise": 2,
        "comprehension": 3,
        "originality": 3,
        "feasibility": 3
      },
      "selected": true,
      "rationale": "It beats the plain timeline (17) by putting the workflow's own mechanism inside the picture: the core/rotating scope split, the disproof step and the one-report cap all map one-to-one onto checkpoint practice, and the measured shift ledger carries the numbers. The timeline shows outcomes but leaves the falsify step invisible."
    },
    {
      "stars": 9,
      "name": "Disproof bench",
      "metaphor": "laboratory bench of hypotheses under test",
      "mechanics": "The audience picks which candidate leads they think survive, then the bench reveals the survivor; interaction-led.",
      "scores": {
        "intent": 3,
        "mapping": 2,
        "evidence": 1,
        "surprise": 3,
        "comprehension": 2,
        "originality": 2,
        "feasibility": 2
      },
      "selected": false
    },
    {
      "stars": 11,
      "name": "Score of rests",
      "metaphor": "musical score of rests and a returning motif",
      "mechanics": "An exhibit performance: 141 bars, mostly rests, 12 notes sound; the CWE-88 motif returns six times; audio-led.",
      "scores": {
        "intent": 2,
        "mapping": 2,
        "evidence": 3,
        "surprise": 3,
        "comprehension": 1,
        "originality": 3,
        "feasibility": 2
      },
      "selected": false
    }
  ],
  "metaphor": {
    "world": "customs inspection checkpoint",
    "mapping": [
      {
        "source": "Bundle job ranking files by weighted risk signals (process execution, HTTP, tokens, file I/O, templates)",
        "target": "Risk profiling that decides which cargo is inspected"
      },
      {
        "source": "CORE=20 highest-risk files scanned every run",
        "target": "Permanent inspection lanes, staffed every shift"
      },
      {
        "source": "ROTATING=20 files offset by day of year",
        "target": "Rotating spot-check lanes that cover the rest over many shifts"
      },
      {
        "source": "phase2b falsification of every candidate",
        "target": "Secondary inspection that tries to clear each flag before anything is seized"
      },
      {
        "source": "create-issue max 1 per run; noop otherwise",
        "target": "At most one seizure report per shift; otherwise 'nothing to declare' in the log"
      },
      {
        "source": "close-older-issues closing an unresolved earlier report",
        "target": "The next shift's report replaces an open earlier one"
      },
      {
        "source": "Merged Copilot PR closing the issue",
        "target": "Case closed by remediation"
      },
      {
        "source": "CWE-88 in 6 of 12 reports",
        "target": "The same concealment method found again across shifts"
      }
    ],
    "mechanics": [
      "composition: 20 fixed lanes beside 20 rotating lanes, booth in the middle, one exit gate on the right",
      "animation: on each step the rotating lanes shift by one window while the fixed lanes stay put, showing scope rotation",
      "revelation: the booth strikes cleared flags and passes at most one survivor, labelled illustrative because rejected counts are not observable",
      "visualization: the measured strip is the shift ledger, an aw.activity grid with one square per day, failure days dashed, 12 report squares closed (blue) or replaced (orange outline), CWE-88 dotted",
      "evidence: Show evidence opens the vulnhunter_bundle scoping YAML and safe-outputs block",
      "interaction: after the stepped story, hovering a stamped cell shows its date, first CWE id and outcome"
    ]
  },
  "layout": "Swimlane hand-off loop: scope, hunt/falsify and fix lanes above a measured one-square-per-day activity grid with KPI tiles",
  "interaction": "Martini-glass ending: hover the 12 report squares (and failed days) in the ledger grid for date, CWE id and outcome; Show evidence for the scoping YAML.",
  "band": {
    "id": "security",
    "role": "The verification-first scanner of the band: findings must survive the agent's own disproof before anyone sees them, and the slide shows what survived and what got fixed."
  },
  "reconsider": [
    "A new [vulnhunter] issue appears, or any finding stays open without a merged fix for more than 7 days.",
    "CWE-88 is no longer the most frequent first CWE id, or a finding after 2026-11-15 is not fixed within 7 days.",
    "Run success drops below 85% over the window, or a new failure cluster appears.",
    "The scope (CORE, ROTATING), the one-issue cap, close-older-issues or the falsification instructions change.",
    "Rejected-lead counts become observable (published scan notes or graders), which would allow the booth to show measured numbers."
  ],
  "review": {
    "stage": "slide",
    "reviewer": "self",
    "scores": {
      "intent": 3,
      "mechanism": 3,
      "grounding": 3,
      "significance": 2,
      "metaphor": 3,
      "delight": 2,
      "visual": 3,
      "originality": 2,
      "honesty": 3,
      "coherence": 2
    },
    "notes": "Slide-stage review by the producing session (no separate editor context), on .stage captures of the 5 Dec 2026 refresh. The plain 12-bar timeline was replaced by the planned shift ledger: an aw.activity grid with one square per day, so the many quiet days are visible as grey and carry the thesis that most days nothing survives. Visual 3: blue vs hollow-orange outcomes plus a dashed failure cue (no red/green), CWE-88 dots and hover titles; the grid and legend clear the Maintainer pill and the dock. Delight 2: the memorable moment is the grid filling mostly grey with sparse blue squares. Coherence 2: no deck-level band arc review. The plan-stage change request was honoured: candidates are labelled illustrative and the not-observable caption is on the slide. The scope-change marker from the plan was dropped as a correlational detail (e7) that would crowd the strip.",
    "tests": {
      "removal": "Without the checkpoint the story still stands: 12 reports in 141 runs, 10 fixed by merged Copilot PRs in a 9.6 h median, half CWE-88 recurring from the first week to the latest report, rejected leads unobservable. Pass.",
      "substitution": "Applied to a generic scanner (e.g. a code-scanning alert triage) the fixed/rotating lane split, the disproof booth and the one-report-per-shift cap with replacement would be false; the mapping depends on CORE/ROTATING, phase2b and close-older-issues. Pass.",
      "causality": "Thesis and beats use no causal words; the before/after scope split (e7) is stated as 'before/after' with no attribution and no impact entry is claimed; no prevented incidents or exploits are stated. Pass."
    }
  }
}
```
