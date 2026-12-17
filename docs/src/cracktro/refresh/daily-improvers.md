---
name: cracktro-refresh-daily-improvers
description: Recompute the measured data on the cracktro "Daily Improvers" slide and update deck/daily-improvers.js.
---

# Refresh: Daily Improvers

Load the installed Cracktro skill first. Never read `docs/public/cracktro/deck/daily-improvers.js` whole; use `grep -n` plus `view_range`.

## Workflows mined

| Workflow file | Repo | Role in the slide's flow | Signal mined |
|---|---|---|---|
| `.github/workflows/duplicate-code-detector.md` | `$REPO` | Detector: files duplicate-code issues | `[duplicate-code]` issues by github-actions |
| Copilot coding agent (not a workflow) | `$REPO` | Fixer: assigned the issues | Copilot assignment (timeline event or current assignee) and merged closing PRs |

## 1. Slide

- Marker: `grep -n "// Daily Improvers (research" docs/public/cracktro/deck/daily-improvers.js`. Group `process`, CSS prefix `du-` (styles: `grep -n "\.du-" docs/public/cracktro/deck.js`).
- Data lives in the SVG builder just before `slides.push`, under the comment `// Measured: gh-aw [duplicate-code] issues ...`:
  - `const DU_MONTHS = [[filed, merged], ...]`: one pair per calendar month, oldest first (13 pairs, Oct 2025 → Oct 2026). Bars are 40 px apart from x=608; more than 13 months overflow the 552 px card.
  - Card header string: `7 Oct 2025 – 26 Oct 2026 (385 days) · snapshot 14 Nov 2026`.
  - Stat array: `["211", "", "issues", "filed"]`, `["144", "p", "assigned", "to Copilot"]`, `["115", "g", "closed by", "merged PRs"]`, `["3.8 h", "", "median issue", "→ merge"]`.
  - Axis labels: `>Oct 2025</text>` (left) and `>Oct 2026</text>` (right).
  - Comment line above `DU_MONTHS` repeats the window.
- `notes:` repeats every number, the window (twice, in words), "112 of them opened by Copilot", the snapshot date and "Since 27 October 2026 the detector opens its pull requests directly".
- The slide has no caption element; the panel header carries the window.
- Also stated in `docs/src/cracktro/content-rules.md`, "Exception: the Daily Improvers slide (20, ...)" bullet.

## 2. Window & snapshot

- Current: FROM `2025-10-07` (first detector issue) to TO `2026-10-26` (last issue before the switch), 385 days inclusive; snapshot `2026-11-14`.
- The detector now uses `create-pull-request` (`.github/workflows/duplicate-code-detector.md`, `title-prefix: "[duplicate-code] "`), so it files no new issues after 26 Oct 2026. Keep FROM/TO fixed unless that changes; a refresh mostly updates the snapshot date and late closures (merged count, median, merged bars).
- If issues resume, roll TO to the last full day before the snapshot, keep FROM, and recompute days as `TO − FROM + 1`. If months exceed 13, drop the oldest months from both the window and `DU_MONTHS` (move FROM to the first of a month) rather than resizing bars.

## 3. Sources

- GitHub issue search on `$REPO`: issues with title prefix `[duplicate-code]` authored by `app/github-actions` (the detector's safe outputs).
- Each issue's timeline: `AssignedEvent` (Copilot) and `ClosedEvent.closer` (merged PR and its `mergedAt`, author).
- Each issue's current `assignees` (some issues were assigned to Copilot at creation and have no event; for example #4615).

## 4. Queries

Run from the repo root with an authenticated `gh` (read-only, prints JSON, no secrets):

```bash
node docs/src/cracktro/refresh/daily-improvers.mjs 2025-10-07 2026-10-26
```

Per month it runs this GraphQL search (≤1,000 hits per query, hence monthly paging) and keeps titles that start with `[duplicate-code]`:

```text
repo:$REPO is:issue in:title "[duplicate-code]" author:app/github-actions created:<a>..<b>
```

Definitions:
- `filed`: prefix-matching issues created in the window.
- `assignedToCopilot`: an `AssignedEvent` to a login matching `/^copilot/i` (`copilot-swe-agent`) OR a current assignee `Copilot`.
- `closedByMergedPR`: first `ClosedEvent` whose closer is a merged `PullRequest`; `mergedPRsByCopilot` counts those PRs authored by Copilot.
- `medianIssueToMergeHours`: median of `PR.mergedAt − issue.createdAt`, one decimal.
- `months`: `[YYYY-MM, filed by issue createdAt, merged by PR mergedAt]`.

Output shape and baseline (snapshot 2026-11-14):

```json
{"window":{"from":"2025-10-07","to":"2026-10-26","days":385},"snapshot":"2026-11-14",
 "filed":211,"assignedToCopilot":144,"closedByMergedPR":115,"mergedPRsByCopilot":112,
 "medianIssueToMergeHours":3.8,
 "months":[["2025-10",30,17],["2025-11",49,30],["2025-12",31,24],["2026-01",0,0],["2026-02",0,0],
  ["2026-03",0,0],["2026-04",0,0],["2026-05",5,2],["2026-06",15,4],["2026-07",19,11],
  ["2026-08",30,17],["2026-09",0,0],["2026-10",32,10]]}
```

Run it once on an unchanged window first; if it does not reproduce the baseline (apart from late closures), stop and investigate before editing.

## 5. Update steps

1. Save the JSON to the session `files/` folder (not the repo).
2. `DU_MONTHS`: replace pairs with `months[i][1..2]`, keeping 7 pairs per line style.
3. Stat array: `filed`, `assignedToCopilot`, `closedByMergedPR`, `"<median> h"`.
4. Panel header: `D Mon YYYY – D Mon YYYY (N days) · snapshot D Mon YYYY` (en dash, middle dot); axis labels to first/last month; update the `// Measured:` comment window.
5. `notes:`: update every number, "112 of them opened by Copilot", both window mentions, "385 days", and "Snapshot taken ...". Keep the sentences "The flow is illustrative, with synthetic files" (must still match `/illustrative|synthetic|simulated/i`) and the 27 October switch sentence.
6. `docs/src/cracktro/content-rules.md`: update the Daily Improvers Exception bullet (window, 211/144/115/3.8 h, snapshot month).
7. Keep `docs/README.md` in sync only if it states these numbers (`grep -n "duplicate-code" docs/README.md`).

## 6. Validation

- `node --check docs/public/cracktro/deck/daily-improvers.js`.
- Preview both steps (Space toggles): `python3 -m http.server 4329 --bind 127.0.0.1 --directory docs/public` (async, detached), open `http://127.0.0.1:4329/cracktro/#daily-improvers` in the browser canvas, reload, screenshot. Check the four stats fit their 138 px columns, bars stay inside the card (tallest bar ≤ ~110 px; the current max is 49), the PR squares fit, and both headers fit.
- Grep that old values are gone: `grep -n "211\|3.8 h\|26 Oct 2026" docs/public/cracktro/deck/daily-improvers.js` should only show intended lines.
- Content rules: no people, no `github/<repo>` refs, no 40-hex SHAs, no new URLs. Tests (from `docs/`, after `npm ci`): `npx playwright test tests/talk.spec.ts`; say so if not run.

## 7. Pitfalls

- Search without `author:app/github-actions` and the `startsWith` check returns 218 prefix matches (some human-filed) and ~400 hits overall, including `[duplicate-code]` PRs; both filters are required.
- Counting Copilot only from timeline events gives 143; include current assignees.
- Use only merged closers; issues closed by unmerged PRs or manually do not count.
- Bucket merged bars by `mergedAt`, not issue creation; a refresh can move bars in old months.
- Link the slide by its stable id `#daily-improvers`; locate it in `deck/daily-improvers.js` by marker.
- `HOLD`, `nIssue`, `nDev` repeat across slides; make `edit` `old_str` unique with `du-`/`DU_MONTHS` context.
- Do not commit the JSON output or touch the illustrative flow (`SEQ`, `SEQ_NOW`, `EDGES`, files).
- Search PRs with `gh search prs`; the issue script's `is:issue` query never sees them.

## Story

Story dossier (`storytelling.md`); validate with `node .github/scripts/prepare_cracktro.mjs --tool story`. Update `evidence`, `thesis` and `review` on refresh; reopen the narrative when a `reconsider` condition fires.

```json story
{
  "id": "daily-improvers",
  "workflows": ["duplicate-code-detector"],
  "status": "measured",
  "intent": {
    "source": "inferred",
    "provenance": [
      ".github/workflows/duplicate-code-detector.md front matter (no intent: field), safe-outputs and evals sections",
      "Creating PR #1293 body (2025-10-06): a Serena-based daily detector that files duplicate-code issues",
      "Workflow history: #1338 and #1954 (route issues to Copilot), #2178 (one issue per pattern, max 3), #12950 (2-day expiry), #17836 (noop), #59695 (Pi engine), #69499 (model routing), #72396 (2026-10-27 switch to create-pull-request)"
    ],
    "problem": "Inferred: near-duplicate Go and JavaScript code accumulates faster than maintainers schedule refactoring, and nobody owns the recurring search for it.",
    "outcome": "Every day at most three concrete duplication fixes reach a developer as reviewable changes, and they are merged or discarded quickly.",
    "mechanism": "A daily scheduled agent analyses recent .go and .cjs changes for duplicated blocks (more than 10 lines or 3+ similar patterns). Until 26 Oct 2026 it filed [duplicate-code] issues assigned to Copilot; since 27 Oct 2026 it opens up to three [duplicate-code] draft pull requests itself or calls noop.",
    "beneficiaries": "Repository maintainers and contributors who read and change the deduplicated code.",
    "success": [
      "Each run completes an analysis and either creates a pull request or calls noop (explicit, evals)",
      "Findings turn into merged fixes (implicit)",
      "Fixes reach merge within hours, not days (implicit, from the 2-day issue expiry)"
    ],
    "questions": [
      "How many findings became merged fixes in the issue era?",
      "What changed after the detector started opening pull requests itself?",
      "Does a developer still shape the fixes before merge?"
    ],
    "evolution": [
      {"when": "2025-10-06", "change": "Created (#1293): Serena detector filing issues."},
      {"when": "2025-10-07..2025-10-22", "change": "Issues routed to the Copilot coding agent; one issue per pattern, max 3 (#1338, #1954, #2178)."},
      {"when": "2026-01-21..2026-02-22", "change": "Grouped issues, 2-day expiry, required noop (#10981, #12950, #17836)."},
      {"when": "2026-09-09..2026-10-16", "change": "Pi engine and model routing (#59695, #69499)."},
      {"when": "2026-10-27", "change": "Switched to create-pull-request draft outputs, retiring the issue hop (#72396)."}
    ]
  },
  "evidence": [
    {
      "id": "e1",
      "level": "mechanism",
      "claim": "The detector runs daily, analyses only .go and .cjs files (tests and workflows excluded), and creates at most three [duplicate-code] draft pull requests or calls noop.",
      "source": ".github/workflows/duplicate-code-detector.md (on.schedule, safe-outputs create-pull-request max 3 draft, evals)"
    },
    {
      "id": "e2",
      "level": "outcome",
      "claim": "Issue era: 211 [duplicate-code] issues filed, 144 assigned to Copilot, 115 closed by merged pull requests (112 authored by Copilot), median 3.8 h from issue to merge.",
      "value": "115/211; 3.8 h",
      "source": "node docs/src/cracktro/refresh/daily-improvers.mjs 2025-10-07 2026-10-26 (refresh/daily-improvers.md query 4a)",
      "window": "2025-10-07..2026-10-26",
      "snapshot": "2026-12-05",
      "uncertainty": "Issues closed by expiry or manually are not counted as fixes; the issue era includes months with zero issues (Jan to Apr and Sep 2026) whose cause is not established."
    },
    {
      "id": "e3",
      "level": "activity",
      "claim": "Monthly filed and merged counts vary from 0 to 49 filed; activity is uneven, not steady.",
      "value": "13 monthly pairs",
      "source": "same run as e2, months[]",
      "window": "2025-10-07..2026-10-26",
      "snapshot": "2026-12-05",
      "uncertainty": "Merged bars bucket by PR mergedAt, so late closures can move older months."
    },
    {
      "id": "e4",
      "level": "outcome",
      "claim": "Direct era: 15 [duplicate-code] draft pull requests opened by the detector, 11 merged, 2 closed unmerged, 2 still open; median 3.6 h from pull request to merge.",
      "value": "11/15; 3.6 h",
      "source": "gh search prs --repo \"$REPO\" '\"[duplicate-code]\" in:title' --created '>=2026-10-27', author github-actions[bot] only (refresh/daily-improvers.md query 4b)",
      "window": "2026-10-27..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "Small n over 39 days; pull requests and issues are different units, and issue→merge versus PR→merge timings start at different moments."
    },
    {
      "id": "e5",
      "level": "outcome",
      "claim": "5 of the 11 merged direct pull requests received follow-up commits before merge; 6 merged as opened.",
      "value": "5/11",
      "source": "gh pr view <n> --json commits for each merged PR in e4",
      "window": "2026-10-27..2026-12-04",
      "snapshot": "2026-12-05",
      "uncertainty": "Follow-up commits come from Copilot, bots or people; commit count does not measure review depth."
    }
  ],
  "narrative": {
    "patterns": ["evolution", "accumulation", "unfinished"],
    "thesis": "For a year the detector handed findings to Copilot as issues and more than half became merged fixes; since 27 Oct it opens the pull request itself, and median time to merge stayed about the same.",
    "structure": "reversal",
    "techniques": ["extended-metaphor", "juxtaposition", "specificity"],
    "beats": [
      {"assertion": "A scheduled research agent finds duplicated code every day.", "evidence": ["e1"], "visual": "Deep Research scans two code cards and highlights a matching block."},
      {"assertion": "For a year it filed issues for Copilot, and more than half became merged fixes.", "evidence": ["e2", "e3"], "visual": "Step 1: the full issue → Copilot → pull request relay with the year-one panel and monthly bars."},
      {"assertion": "Since 27 Oct the issue hop is gone: the detector opens the draft pull request itself.", "evidence": ["e1", "e4"], "visual": "Step 2: issue and assignment wires dim, a new wire runs from the scan straight to the pull request."},
      {"assertion": "Fixes still merge within hours, and developers still refine and decide each one.", "evidence": ["e4", "e5"], "visual": "Direct-era panel: one square per pull request, merged, closed or open, plus refined-before-merge count."}
    ],
    "limits": [
      "Issues and pull requests are different units, so the two eras are juxtaposed, not compared as rates (e2, e4).",
      "The direct era is 39 days and 15 pull requests (e4).",
      "No claim is made about why the hand-off changed or about code-quality impact.",
      "Months without issues in the first year are shown but not explained (e3)."
    ]
  },
  "concepts": [
    {"stars": 5, "name": "Two-era annotated chart", "metaphor": "none", "mechanics": "Monthly bars for issues and pull requests with a vertical 27 Oct annotation and two KPI rows.", "scores": {"intent": 3, "mapping": 2, "evidence": 3, "surprise": 1, "comprehension": 3, "originality": 1, "feasibility": 3}, "selected": false},
    {"stars": 7, "name": "Relay loses a runner", "metaphor": "relay race that drops a hand-off leg", "mechanics": "The existing swimlane relay runs first; one step dims the issue leg and reroutes the baton from the scan straight to the pull request, swapping the measured panel.", "scores": {"intent": 3, "mapping": 3, "evidence": 3, "surprise": 2, "comprehension": 3, "originality": 2, "feasibility": 3}, "selected": true, "rationale": "Reuses the slide's own lanes, makes the evolution a single visible change and keeps both measured eras honest side by side in time."},
    {"stars": 9, "name": "Pull request wall", "metaphor": "museum wall of framed fixes", "mechanics": "Every issue-era and direct-era fix framed as a tile; the audience hovers tiles to read their path and time to merge.", "scores": {"intent": 2, "mapping": 2, "evidence": 3, "surprise": 2, "comprehension": 2, "originality": 3, "feasibility": 2}, "selected": false}
  ],
  "metaphor": {
    "world": "relay race that drops a hand-off leg",
    "mapping": [
      {"source": "First runner", "target": "Deep Research scan"},
      {"source": "Baton pass to a second runner", "target": "Issue filed and assigned to Copilot"},
      {"source": "Anchor leg and finish line", "target": "Developer review and merge"},
      {"source": "Course redrawn without the middle leg", "target": "Detector opens the draft pull request itself"}
    ],
    "mechanics": [
      "animation: the token travels lane to lane in the year-one loop",
      "revelation: one step dims the issue and assignment wires and lights a direct wire from scan to pull request",
      "visualization: the measured panel swaps from monthly issue bars to one square per direct pull request (check, cross, ellipsis glyphs)"
    ]
  },
  "layout": "Swimlane hand-off loop: research, assign and refine lanes with a measured panel under the assign lane that changes per step",
  "interaction": "Two in-slide steps: issue era, then direct pull requests; Back returns to the issue era.",
  "band": {"id": "process", "role": "Pattern slide heading the improvers column: scheduled research turned into small reviewed fixes, and how the hand-off evolved."},
  "reconsider": [
    "The detector changes outputs again (back to issues, or non-draft or auto-merged pull requests).",
    "Direct-era merge rate drops below half, or median PR→merge exceeds 24 h.",
    "The direct era passes 60 pull requests, enough for monthly bars instead of squares."
  ],
  "review": {
    "stage": "slide",
    "reviewer": "self",
    "scores": {"intent": 3, "mechanism": 3, "grounding": 3, "significance": 2, "metaphor": 2, "delight": 2, "visual": 2, "originality": 2, "honesty": 3, "coherence": 3},
    "notes": "Self review after preview screenshots of both steps; no separate editor context. The second step adds the slide's missing turn (evolution) while keeping the illustrative flow and both measured windows labelled.",
    "tests": {
      "removal": "Without step 2 the slide shows a retired mechanism as current; without step 1 the year-one evidence is lost.",
      "substitution": "Applied to another improver (test or perf) the reroute would only fit if it also switched to direct pull requests, so the step is specific to this detector.",
      "causality": "Thesis and beats use 'since' and 'stayed about the same' with no attribution; the notes say the timing match does not explain the switch."
    }
  }
}
```
